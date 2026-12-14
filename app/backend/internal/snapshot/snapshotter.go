package snapshot

import (
	"context"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"time"

	"hexokit/internal/gitinfo"
	"hexokit/internal/tmux"
)

const (
	// defaultCheckInterval is the debounce tick: each tick compares every
	// covered server's control-mode generation counter (an in-memory int read,
	// zero subprocess cost) against the last written one; a write lands only
	// after the counter has been stable for one full tick, so event bursts
	// coalesce into one capture.
	defaultCheckInterval = 2 * time.Second
	// defaultSafetyInterval is the per-server safety cadence: even with no
	// generation movement, capture and write-if-changed at least this often
	// (covers missed notifications and layout-invisible drift). Mirrors the
	// SSE hub's safety-poll backstop pattern at a far coarser cadence —
	// snapshots need freshness, not UI latency.
	defaultSafetyInterval = 60 * time.Second
	// defaultAuditWindow bounds how long a NoteAuditedKill annotation stays
	// pending: a socket removal within this window of an audited kill is
	// tombstoned as auditedKill. Generous relative to kill→socket-removal
	// latency (normally <1s).
	defaultAuditWindow = 30 * time.Second
	// defaultMaxHold bounds how long the debounce may defer a dirty server's
	// write while its generation keeps churning (e.g. continuous window
	// cycling). Without it, an event landing every tick would starve writes
	// until the churn stops; with it, a sustained burst still snapshots at
	// least every maxHold.
	defaultMaxHold = 15 * time.Second
)

// ServerSource enumerates the covered tmux servers and their control-mode
// generation counters. Implemented by *tmuxctl.Supervisor: its client set is
// exactly the covered set (rk-test-*/.lock sockets already excluded), so the
// snapshotter inherits the daemon's scope filter with no new enumeration
// logic.
type ServerSource interface {
	Sockets() []string
	Generation(name string) int64
}

// captureFunc captures one server's layout. Production: CaptureServer. Tests
// inject a stub.
type captureFunc func(ctx context.Context, server string) (*Snapshot, error)

// ephemeralFunc reports whether a server carries the @rk_ephemeral opt-out
// mark. Production: tmux.IsEphemeralServer. Tests inject a stub.
type ephemeralFunc func(ctx context.Context, server string) (bool, error)

// listPanesFunc enumerates a server's panes (by owning window id) — the cheap
// per-tick read behind the git-info stamp. Production: tmux.ListLayoutPanes.
// Tests inject a stub.
type listPanesFunc func(ctx context.Context, server string) (map[string][]tmux.LayoutPane, error)

// resolveBranchesFunc resolves each cwd's git branch via the shared TTL-cached
// resolver. Production: gitinfo.ResolveBranches. Tests inject a stub so the
// stamp gate can be exercised without a live git tree.
type resolveBranchesFunc func(ctx context.Context, cwds []string) map[string]string

// setPaneOptionFunc stamps one pane user-option. Production: tmux.SetPaneOption.
// Tests inject a recorder.
type setPaneOptionFunc func(ctx context.Context, paneID, server, option, value string) error

// stampedGit is a pane's last-stamped git-info triple — the only-on-change
// comparison key. The zero value matches an unstamped pane (all three options
// unset read empty), so a pane whose derived triple is all-empty (an empty-cwd
// pane) issues no writes. A new no-repo pane still stamps its non-empty pathtail
// once on first sight, then goes quiet.
type stampedGit struct {
	branch   string
	worktree string
	pathtail string
}

// serverState is the per-server debounce/safety bookkeeping. All three fields
// advance only after a SUCCESSFUL pass (capture ok, write landed or deduped)
// — a failed capture leaves them untouched so the server is due again on the
// very next tick instead of waiting out the safety interval.
type serverState struct {
	lastSeenGen int64
	writtenGen  int64
	lastPass    time.Time // last successful pass (event or safety)
	// dirtySince marks when the generation was first observed ahead of
	// writtenGen; zero while clean. Drives the maxHold churn bound.
	dirtySince time.Time
	// active is true while the server's latest settled observation held >= 1
	// user-facing session (excluding infra/ephemeral servers).
	active bool
	// emptyPending is true after a 0-session capture of a previously active
	// server; the next tick re-checks so a transient session-recreation gap
	// does not drop the server from .active.json, while an emptied _rk-ctl
	// server leaves after one stable tick.
	emptyPending bool
}

// Snapshotter periodically persists layout snapshots for every covered server
// and tombstones a server's latest snapshot when its socket is removed. It is
// wired in `rk serve` next to the tmuxctl Supervisor and stops with the serve
// context. All failures degrade to log lines — snapshotting must never take
// down or block serving.
type Snapshotter struct {
	src       ServerSource
	store     *Store
	capture   captureFunc
	ephemeral ephemeralFunc

	// Git-info stamp seams (production defaults set in NewSnapshotter).
	listPanes       listPanesFunc
	resolveBranches resolveBranchesFunc
	setPaneOption   setPaneOptionFunc

	checkInterval  time.Duration
	safetyInterval time.Duration
	auditWindow    time.Duration
	maxHold        time.Duration

	// now is a clock seam for tests.
	now func() time.Time
	// bootID is the host boot identifier stamped into .active.json.
	bootID string

	// stampMu guards stamped. The tick goroutine is its only writer, but the
	// lock keeps the map race-safe against tests that drive stampGitInfo
	// directly and documents the ownership.
	stampMu sync.Mutex
	// stamped is the per-server, per-pane last-stamped git triple behind the
	// only-on-change write gate. Pruned as panes disappear (in stampGitInfo)
	// and as servers leave coverage (in tick), so it stays bounded.
	stamped map[string]map[string]stampedGit

	mu      sync.Mutex
	servers map[string]*serverState
	// auditedAt records the last NoteAuditedKill per server, consumed by
	// OnServerRemoved within auditWindow.
	auditedAt map[string]time.Time
	// removedEpoch counts socket removals per server. snapshot() reads it
	// before capturing and re-checks it under writeMu before writing, so an
	// in-flight capture that raced OnServerRemoved can never land after the
	// tombstone and resurrect a "live" latest for a dead server. Never
	// cleaned — bounded by the distinct server names seen in one daemon
	// lifetime.
	removedEpoch map[string]uint64

	// writeMu serializes store writes against tombstoning: OnServerRemoved
	// bumps removedEpoch FIRST, then takes writeMu to tombstone — a write
	// already inside writeMu completes before the tombstone (and is
	// legitimately part of it); any write acquiring writeMu afterwards
	// observes the bumped epoch and drops.
	writeMu sync.Mutex
	// activeInitialized and lastWrittenActive are guarded by writeMu and
	// suppress steady-state .active.json rewrites when membership is unchanged.
	activeInitialized bool
	lastWrittenActive []string
}

// NewSnapshotter constructs a Snapshotter over the given source and store
// with production intervals.
func NewSnapshotter(src ServerSource, store *Store) *Snapshotter {
	return &Snapshotter{
		src:             src,
		store:           store,
		capture:         CaptureServer,
		ephemeral:       tmux.IsEphemeralServer,
		listPanes:       tmux.ListLayoutPanes,
		resolveBranches: gitinfo.ResolveBranches,
		setPaneOption:   tmux.SetPaneOption,
		checkInterval:   defaultCheckInterval,
		safetyInterval:  defaultSafetyInterval,
		auditWindow:     defaultAuditWindow,
		maxHold:         defaultMaxHold,
		now:             time.Now,
		bootID:          HostBootID(context.Background()),
		stamped:         map[string]map[string]stampedGit{},
		servers:         map[string]*serverState{},
		auditedAt:       map[string]time.Time{},
		removedEpoch:    map[string]uint64{},
	}
}

// Start launches the tick loop in a goroutine. It exits when ctx is done.
func (s *Snapshotter) Start(ctx context.Context) {
	go s.run(ctx)
}

func (s *Snapshotter) run(ctx context.Context) {
	ticker := time.NewTicker(s.checkInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}

// tick runs one debounce/safety pass over the covered servers.
func (s *Snapshotter) tick(ctx context.Context) {
	sockets := s.src.Sockets()
	covered := make(map[string]bool, len(sockets))
	now := s.now()

	for _, server := range sockets {
		covered[server] = true
		gen := s.src.Generation(server)

		s.mu.Lock()
		st, seen := s.servers[server]
		if !seen {
			st = &serverState{}
			s.servers[server] = st
		}
		prevSeen := st.lastSeenGen
		st.lastSeenGen = gen
		var due bool
		switch {
		case !seen:
			// First observation (daemon start or newly covered server):
			// snapshot immediately so coverage begins without waiting a full
			// safety interval.
			due = true
		case st.emptyPending:
			// Re-check a previously active server that captured 0 sessions on
			// the next tick without waiting out safetyInterval.
			due = true
		case gen == st.writtenGen:
			// No event movement: safety pass when due.
			st.dirtySince = time.Time{}
			due = now.Sub(st.lastPass) >= s.safetyInterval
		default:
			// Dirty. Write once the burst has been stable for one full tick,
			// or when it has churned continuously past maxHold.
			if st.dirtySince.IsZero() {
				st.dirtySince = now
			}
			due = gen == prevSeen || now.Sub(st.dirtySince) >= s.maxHold
		}
		s.mu.Unlock()

		if due {
			// Bookkeeping advances only after a successful pass: a failed
			// capture leaves lastPass/writtenGen untouched, so the server is
			// due again on the very next tick (retry) instead of being
			// bookkept as written and parked until the safety interval. The
			// entry may have been deleted by a concurrent OnServerRemoved —
			// then there is nothing to advance.
			if ok, hasSessions, isEphemeral := s.snapshot(ctx, server); ok {
				s.mu.Lock()
				if st, exists := s.servers[server]; exists {
					st.lastPass = now
					st.writtenGen = gen
					st.dirtySince = time.Time{}
					switch {
					case isEphemeral:
						st.active = false
						st.emptyPending = false
					case hasSessions:
						st.active = true
						st.emptyPending = false
					case st.active:
						if !st.emptyPending {
							st.emptyPending = true
						} else {
							st.active = false
							st.emptyPending = false
						}
					default:
						st.emptyPending = false
					}
				}
				s.mu.Unlock()
			}
		}

		// Stamp per-pane git info EVERY tick, independent of the capture's
		// debounce/safety gating: a branch checkout moves no tmux generation
		// counter, so gating stamping on `due` would lag branch changes by up
		// to the safety interval. The read is cheap (one list-panes plus
		// TTL-cached, subprocess-free branch resolution) and writes are
		// only-on-change, so a steady state issues no set-option calls.
		s.stampGitInfo(ctx, server)
	}

	// Drop bookkeeping for servers no longer covered (their tombstoning is
	// handled by OnServerRemoved, not the tick).
	s.mu.Lock()
	for server := range s.servers {
		if !covered[server] {
			delete(s.servers, server)
		}
	}
	s.mu.Unlock()

	// Drop the git-stamp cache for servers no longer covered so it stays
	// bounded (per-pane pruning within a covered server happens in
	// stampGitInfo).
	s.stampMu.Lock()
	for server := range s.stamped {
		if !covered[server] {
			delete(s.stamped, server)
		}
	}
	s.stampMu.Unlock()

	s.syncActiveCohort(now)
}

// stampGitInfo stamps each of the server's panes with its derived git branch,
// worktree badge, and path tail as pane user-options (PaneGitBranchOption /
// PaneGitWorktreeOption / PanePathTailOption), so the managed
// pane-border-format reads those options instead of forking `#()` git jobs at
// draw time. Values are single-sourced from internal/gitinfo (the sidebar's
// resolver), so the border shows exactly what the sidebar shows. Writes are
// only-on-change against the per-pane last-stamped cache, and each is
// best-effort: a set-option failure is logged and never aborts the tick or the
// other panes. Every failure degrades to a log line — stamping must never take
// down or block serving.
func (s *Snapshotter) stampGitInfo(ctx context.Context, server string) {
	panesByWindow, err := s.listPanes(ctx, server)
	if err != nil {
		if tmux.IsServerGone(err) {
			slog.Debug("snapshot: git-stamp pane list skipped, server gone", "server", server, "err", err)
		} else {
			slog.Warn("snapshot: git-stamp pane list failed", "server", server, "err", err)
		}
		return
	}

	type paneRef struct{ id, cwd string }
	var panes []paneRef
	present := make(map[string]bool)
	var cwds []string
	for _, ps := range panesByWindow {
		for _, p := range ps {
			if p.PaneID == "" {
				continue
			}
			panes = append(panes, paneRef{id: p.PaneID, cwd: p.Cwd})
			present[p.PaneID] = true
			if p.Cwd != "" {
				cwds = append(cwds, p.Cwd)
			}
		}
	}
	branches := s.resolveBranches(ctx, cwds)

	// Diff against the last-stamped values under the lock, then release it
	// before issuing tmux writes (subprocess round-trips must not be held under
	// a lock). The tick goroutine is the sole writer of stamped, so the cache
	// is stable across the unlocked write phase.
	type paneWrite struct{ paneID, option, value string }
	// A pane whose derived triple changed: its target (want) and the value the
	// cache held before (prev). The cache is committed AFTER the writes land, per
	// option, so a failed set-option keeps that option's prev value and the next
	// tick re-attempts it — rather than optimistically recording a stamp that
	// never reached tmux (which would go stale until the value next changed or
	// the daemon restarted).
	type paneChange struct {
		id         string
		want, prev stampedGit
	}
	var writes []paneWrite
	var changes []paneChange

	s.stampMu.Lock()
	last := s.stamped[server]
	if last == nil {
		last = map[string]stampedGit{}
		s.stamped[server] = last
	}
	for id := range last {
		if !present[id] {
			delete(last, id) // pane closed — prune so the cache stays bounded
		}
	}
	for _, p := range panes {
		want := stampedGit{
			branch:   branches[p.cwd],
			pathtail: gitinfo.PathTail(p.cwd),
		}
		if gitinfo.IsWorktree(p.cwd) {
			want.worktree = tmux.PaneGitWorktreeBadge
		}
		prev := last[p.id] // zero value == unstamped (all empty)
		if want == prev {
			continue
		}
		if want.branch != prev.branch {
			writes = append(writes, paneWrite{p.id, tmux.PaneGitBranchOption, want.branch})
		}
		if want.worktree != prev.worktree {
			writes = append(writes, paneWrite{p.id, tmux.PaneGitWorktreeOption, want.worktree})
		}
		if want.pathtail != prev.pathtail {
			writes = append(writes, paneWrite{p.id, tmux.PanePathTailOption, want.pathtail})
		}
		changes = append(changes, paneChange{id: p.id, want: want, prev: prev})
	}
	s.stampMu.Unlock()

	// Issue the writes (subprocess round-trips) outside the lock, recording which
	// (pane, option) writes FAILED so the commit below skips them.
	failed := map[string]map[string]bool{}
	for _, w := range writes {
		if err := s.setPaneOption(ctx, w.paneID, server, w.option, w.value); err != nil {
			slog.Debug("snapshot: git-stamp set-option failed",
				"server", server, "pane", w.paneID, "option", w.option, "err", err)
			if failed[w.paneID] == nil {
				failed[w.paneID] = map[string]bool{}
			}
			failed[w.paneID][w.option] = true
		}
	}

	// Commit the last-stamped cache per option: a field whose write failed keeps
	// its prev value, so the next tick re-attempts exactly that option. The tick
	// goroutine is the sole writer of `stamped`, and no pane in `changes` can have
	// been pruned since the section above (pruning happens only there and in the
	// tick-level cleanup after this returns), so re-locking is race-free.
	if len(changes) > 0 {
		s.stampMu.Lock()
		if last = s.stamped[server]; last != nil {
			for _, c := range changes {
				eff := c.want
				if f := failed[c.id]; f != nil {
					if f[tmux.PaneGitBranchOption] {
						eff.branch = c.prev.branch
					}
					if f[tmux.PaneGitWorktreeOption] {
						eff.worktree = c.prev.worktree
					}
					if f[tmux.PanePathTailOption] {
						eff.pathtail = c.prev.pathtail
					}
				}
				last[c.id] = eff
			}
		}
		s.stampMu.Unlock()
	}
}

// snapshot captures and persists one server, degrading every failure to a log
// line. It reports whether the pass succeeded — the tick loop advances its
// per-server bookkeeping only on success. The ephemeral opt-out read happens
// HERE, only at due passes (first observation, event-due, safety-due), never
// on every tick; an ephemeral skip also counts as a successful pass so the
// marked server is re-read only on generation movement or the safety cadence
// (the safety interval doubles as the un-mark detection bound). A dead-server
// capture error (the socket-removal race) is expected and logs at Debug;
// anything else warns. A capture that raced OnServerRemoved (removedEpoch
// advanced while it was in flight) is dropped under writeMu so it can never
// land after the tombstone.
func (s *Snapshotter) snapshot(ctx context.Context, server string) (ok bool, hasSessions bool, isEphemeral bool) {
	s.mu.Lock()
	epoch := s.removedEpoch[server]
	s.mu.Unlock()

	eph, err := s.ephemeral(ctx, server)
	if err != nil {
		// A failed read degrades to a log line and the pass proceeds as
		// not-ephemeral — snapshot coverage is the safer default.
		slog.Warn("snapshot: ephemeral read failed, proceeding as durable", "server", server, "err", err)
	} else if eph {
		return s.retire(ctx, server, epoch), false, true
	}

	snap, err := s.capture(ctx, server)
	if err != nil {
		if tmux.IsServerGone(err) {
			slog.Debug("snapshot: capture skipped, server gone", "server", server, "err", err)
		} else {
			slog.Warn("snapshot: capture failed", "server", server, "err", err)
		}
		return false, false, false
	}

	hasSessions = snap.SessionCount() > 0

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	removed := s.removedEpoch[server] != epoch
	s.mu.Unlock()
	if removed {
		slog.Debug("snapshot: write dropped, server removed mid-capture", "server", server)
		return false, false, false
	}
	wrote, err := s.store.Write(snap)
	if err != nil {
		slog.Warn("snapshot: write failed", "server", server, "err", err)
		return false, false, false
	}
	if wrote {
		slog.Debug("snapshot: written", "server", server,
			"sessions", snap.SessionCount(), "windows", snap.WindowCount())
	}
	return true, hasSessions, false
}

// retire handles a due pass for an ephemeral-marked server: no capture, no
// write — it removes the server's existing latest (the first-observation
// snapshot may have landed before the mark was set) and reports pass success
// so bookkeeping advances. The retire runs under writeMu with the same
// removedEpoch drop rule as writes, so a server removed mid-pass keeps its
// tombstone path. Retire failures degrade to a log line and a failed pass
// (retry next tick); a server removed mid-pass is not a failure — the tick
// drops its bookkeeping anyway.
func (s *Snapshotter) retire(_ context.Context, server string, epoch uint64) bool {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	removed := s.removedEpoch[server] != epoch
	s.mu.Unlock()
	if removed {
		slog.Debug("snapshot: retire skipped, server removed mid-pass", "server", server)
		return true
	}
	if err := s.store.RetireLatest(server); err != nil {
		slog.Warn("snapshot: retire latest failed", "server", server, "err", err)
		return false
	}
	slog.Debug("snapshot: ephemeral server skipped, latest retired", "server", server)
	return true
}

// NoteAuditedKill records that the named server is about to be (or was just)
// killed through run-kit's audited kill path (POST /api/servers/kill). A
// socket removal observed within auditWindow tombstones as auditedKill.
func (s *Snapshotter) NoteAuditedKill(server string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditedAt[server] = s.now()
}

// OnServerRemoved tombstones the server's latest snapshot — the moment a
// server dies is exactly when its snapshot becomes valuable. Wired to the
// Supervisor's socket-removed seam. Best-effort: errors are logged, never
// propagated (the caller is the supervisor's event loop).
func (s *Snapshotter) OnServerRemoved(server string) {
	now := s.now()

	s.mu.Lock()
	// Bump the removed epoch BEFORE taking writeMu: an in-flight capture
	// re-checks the epoch under writeMu before writing, so once the bump is
	// visible no late write can resurrect a "live" latest after the tombstone.
	s.removedEpoch[server]++
	audited := false
	if at, ok := s.auditedAt[server]; ok && now.Sub(at) <= s.auditWindow {
		audited = true
	}
	delete(s.auditedAt, server)
	delete(s.servers, server)
	s.mu.Unlock()

	// writeMu waits out any write already in flight (pre-bump — its latest is
	// then legitimately part of the tombstone) and excludes later ones.
	s.writeMu.Lock()
	created, err := s.store.Tombstone(server, now, audited)
	s.syncActiveCohortLocked(now)
	s.writeMu.Unlock()
	if err != nil {
		slog.Warn("snapshot: tombstone failed", "server", server, "err", err)
		return
	}
	if !created {
		// No latest snapshot existed — nothing was tombstoned.
		slog.Debug("snapshot: dead server had no snapshot to tombstone", "server", server)
		return
	}
	slog.Info("snapshot: tombstoned dead server", "server", server, "audited", audited)
}

func (s *Snapshotter) activeServerSlice() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.servers))
	for srv, st := range s.servers {
		if st.active && !infraServerName(srv) {
			out = append(out, srv)
		}
	}
	sort.Strings(out)
	return out
}

func (s *Snapshotter) syncActiveCohort(now time.Time) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.syncActiveCohortLocked(now)
}

// syncActiveCohortLocked persists .active.json when the sorted active server
// slice changes. Caller must hold writeMu.
func (s *Snapshotter) syncActiveCohortLocked(now time.Time) {
	next := s.activeServerSlice()

	if !s.activeInitialized {
		// On a pre-upgrade store with lingering legacy snapshots and no active
		// servers yet, avoid creating .active.json until an active server
		// appears so pre-upgrade reboot offers are not prematurely hidden.
		if len(next) == 0 && !s.store.HasActiveCohort() && s.store.HasLegacyLingeringOffers() {
			return
		}
		if prev, err := s.store.LoadActiveCohort(); err == nil && prev != nil &&
			prev.BootID == s.bootID && slices.Equal(prev.Servers, next) {
			s.lastWrittenActive = prev.Servers
			s.activeInitialized = true
			return
		}
	}

	if s.activeInitialized && slices.Equal(next, s.lastWrittenActive) {
		return
	}
	if err := s.store.WriteActiveCohort(s.bootID, now, next); err != nil {
		slog.Warn("snapshot: write active cohort failed", "err", err)
		return
	}
	s.lastWrittenActive = next
	s.activeInitialized = true
}
