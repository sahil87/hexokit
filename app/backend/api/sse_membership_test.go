package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hexokit/internal/sessions"
	"hexokit/internal/tmux"
)

type testSocketInventory struct {
	mu           sync.Mutex
	names        map[string]bool
	changedNames map[string]bool
	changed      chan struct{}
}

func newTestSocketInventory(names ...string) *testSocketInventory {
	inventory := &testSocketInventory{
		names: make(map[string]bool), changedNames: make(map[string]bool), changed: make(chan struct{}),
	}
	for _, name := range names {
		inventory.names[name] = true
	}
	return inventory
}

func (s *testSocketInventory) SocketInventory() (map[string]bool, map[string]bool, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changedNames := maps.Clone(s.changedNames)
	clear(s.changedNames)
	return maps.Clone(s.names), changedNames, s.changed
}

func (s *testSocketInventory) set(name string, present bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if present {
		s.names[name] = true
		s.changedNames[name] = true
	} else {
		delete(s.names, name)
		delete(s.changedNames, name)
	}
	close(s.changed)
	s.changed = make(chan struct{})
}

func startTestMembership(t *testing.T, hub *sseHub, source socketInventory, probe managedSocketCheck, interval time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		hub.watchManagedSockets(ctx, source, probe, interval)
	}()
	t.Cleanup(func() { cancel(); <-done })
}

// Existing and new sockets become eligible once marked. A failed mark read
// preserves the last known classification for a live name when the error is transient.
func TestSSEManagedSocketDiscovery(t *testing.T) {
	t.Setenv(tmux.ServerAllowlistEnv, "managed,external,new,bad name,rk-test-excluded")
	source := newTestSocketInventory("managed", "external", "restricted", "bad name", "rk-test-excluded")
	var adopted, failRead atomic.Bool
	unexpected := make(chan string, 8)
	check := func(_ context.Context, name string) (bool, error) {
		switch name {
		case "managed":
			if failRead.Load() {
				return false, errors.New("temporary failure")
			}
			return true, nil
		case "external":
			return adopted.Load(), nil
		case "new":
			return true, nil
		default:
			select {
			case unexpected <- name:
			default:
			}
			return true, nil
		}
	}
	hub := newSSEHub(&slowSessionFetcher{}, nil, nil, nil)
	startTestPoll(t, hub)
	startTestMembership(t, hub, source, check, 20*time.Millisecond)

	waitForCond(t, "managed server discovered", time.Second, func() bool {
		return maps.Equal(hub.pollSet(), map[string]bool{"managed": true})
	})
	failRead.Store(true)
	adopted.Store(true)
	waitForCond(t, "adoption of an existing socket", time.Second, func() bool {
		return maps.Equal(hub.pollSet(), map[string]bool{"managed": true, "external": true})
	})
	source.set("new", true)
	waitForCond(t, "new managed socket discovered", time.Second, func() bool {
		return maps.Equal(hub.pollSet(), map[string]bool{"managed": true, "external": true, "new": true})
	})
	source.set("external", false)
	waitForCond(t, "removed socket left the poll set", time.Second, func() bool {
		return maps.Equal(hub.pollSet(), map[string]bool{"managed": true, "new": true})
	})
	select {
	case name := <-unexpected:
		t.Fatalf("managed probe reached excluded socket %q", name)
	default:
	}
}

// Progress admitting a managed name survives unrelated socket churn during
// its probe, even when those events would otherwise invalidate every pass.
func TestSSEManagedAdmissionSurvivesUnrelatedSocketChurn(t *testing.T) {
	const server = "managed"
	t.Setenv(tmux.ServerAllowlistEnv, server)
	source := newTestSocketInventory(server)
	hub := newSSEHub(&countingSessionFetcher{}, nil, nil, nil)
	hub.safetyInterval = time.Hour
	var probes atomic.Int64
	probe := func(_ context.Context, _ string) (bool, error) {
		if count := probes.Add(1); count <= 10 {
			source.set("disallowed", count%2 == 1)
		}
		return true, nil
	}
	startTestMembership(t, hub, source, probe, time.Hour)
	startTestPoll(t, hub)
	waitForCond(t, "managed server observed during unrelated churn", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return hub.previousJSON[server] != ""
	})
	if got := probes.Load(); got != 1 {
		t.Fatalf("managed server was probed %d times after one admission, want 1", got)
	}
}

// A stale file receives its gone-triggered re-probe, then unrelated socket
// events and an explicit adoption refresh leave it for the periodic check.
func TestSSEManagedStaleSocketWaitsForMembershipInterval(t *testing.T) {
	const dead, other = "dead", "other"
	t.Setenv(tmux.ServerAllowlistEnv, "dead,other,neighbor")
	source := newTestSocketInventory(dead, other)
	fetcher := &operatorQueueSessionFetcher{result: []sessions.ProjectSession{{Name: "live"}}}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = time.Hour
	var deadProbes, otherProbes atomic.Int64
	var otherRemoved atomic.Bool
	probe := func(_ context.Context, name string) (bool, error) {
		if name == dead && deadProbes.Add(1) > 1 {
			return false, errors.New("no server running")
		}
		if name == other {
			otherProbes.Add(1)
			return !otherRemoved.Load(), nil
		}
		return true, nil
	}
	startTestMembership(t, hub, source, probe, time.Hour)
	startTestPoll(t, hub)
	waitForHubSnapshot(t, hub, dead, "live")
	waitForHubSnapshot(t, hub, other, "live")
	fetcher.setResult(nil, errors.New("no server running"))
	hub.wake(dead)
	waitForCond(t, "gone re-probe removed the dead name", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return !hub.managedServers[dead] && deadProbes.Load() == 2
	})
	fetcher.setResult([]sessions.ProjectSession{{Name: "live"}}, nil)
	for _, present := range []bool{true, false, true, false} {
		source.set("neighbor", present)
		waitForCond(t, "unrelated socket change published", time.Second, func() bool {
			return hub.pollSet()["neighbor"] == present
		})
	}
	otherRemoved.Store(true)
	hub.refreshManagedSocket(other)
	waitForCond(t, "explicit refresh reached the requested name", time.Second, func() bool {
		return !hub.pollSet()[other] && otherProbes.Load() >= 2
	})
	if got := deadProbes.Load(); got != 2 {
		t.Fatalf("stale socket probed %d times, want startup and one gone re-probe", got)
	}
}

// Reaps record servers for the PR-nudge sweep under the hub lock while the
// poll loop sweeps the tracker unlocked. Under -race this fails if the sweep
// ever reads the live map instead of one it swapped out.
func TestSSEReapedServersReachPRNudgeSweepWithoutRace(t *testing.T) {
	hub := newSSEHub(&countingSessionFetcher{}, nil, nil, nil)
	hub.safetyInterval = time.Hour
	if hub.getPRNudge() == nil {
		t.Fatal("hub has no PR-nudge tracker; the sweep under test would not run")
	}
	startTestPoll(t, hub)
	for i := range 2000 {
		hub.mu.Lock()
		hub.reapServerLocked(fmt.Sprintf("reaped-%d", i))
		hub.mu.Unlock()
		runtime.Gosched()
	}
	waitForCond(t, "poll loop drained every reaped server", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return len(hub.retiredPRNudgeServers) == 0
	})
}

// Watcher removal reaps headless state immediately, retains it for viewers,
// and waits for an already claimed poll to fold before clearing its state.
func TestSSEManagedDepartureReapsHeadlessState(t *testing.T) {
	const departed, viewed, pending = "departed", "viewed", "pending"
	t.Setenv(tmux.ServerAllowlistEnv, "departed,viewed,pending")
	source := newTestSocketInventory(departed, viewed, pending)
	hub := newSSEHub(&operatorQueueSessionFetcher{result: []sessions.ProjectSession{{Name: "observed"}}}, nil, nil, nil)
	startTestMembership(t, hub, source, func(context.Context, string) (bool, error) { return true, nil }, time.Hour)
	waitForCond(t, "watcher admitted all three names", time.Second, func() bool { return len(hub.pollSet()) == 3 })
	for _, name := range []string{departed, viewed, pending} {
		runTestPollUnit(t, hub, name)
		foldTestPollResults(hub)
		hub.broadcastSessionOrder(name, []string{"observed"})
	}
	viewer := newTestStateConn(hub, "viewer", 16)
	hub.stateSubscribe(viewer, clientMsg{Op: opSubscribe, Kind: kindServer, Key: viewed, Req: 1})
	runTestPollUnit(t, hub, pending) // Hold its claim until after removal.
	for _, name := range []string{departed, viewed, pending} {
		source.set(name, false)
	}
	waitForCond(t, "watcher removed all three names", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return len(hub.managedServers) == 0
	})
	assertSnapshots := func(name string, want bool) {
		t.Helper()
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		if (hub.cache[name] != nil) != want || (hub.previousJSON[name] != "") != want || (hub.previousOrderJSON[name] != "") != want {
			t.Errorf("cached state for %s has unexpected presence, want %t", name, want)
		}
	}
	assertSnapshots(departed, false)
	assertSnapshots(viewed, true)
	assertSnapshots(pending, true)
	foldTestPollResults(hub)
	assertSnapshots(pending, false)
	assertSnapshots(viewed, true)
	if !hub.pollSet()[viewed] {
		t.Fatal("watcher removal dropped a client subscription")
	}
}

// A departure must stay pending while a viewer or poll claim needs the
// snapshot, regardless of which one finishes first. Readmission cancels it.
func TestSSEManagedDepartureReapSurvivesViewerChurn(t *testing.T) {
	type step struct {
		event  string
		cached bool
	}
	for _, tc := range []struct {
		name  string
		steps []step
	}{
		{"idle, then viewer joins", []step{{"remove", false}, {"subscribe", false}, {"disconnect", false}}},
		{"viewer present with no poll", []step{{"subscribe", true}, {"remove", true}, {"disconnect", false}}},
		{"viewer crosses fold", []step{{"poll", true}, {"remove", true}, {"subscribe", true}, {"fold", true}, {"disconnect", false}}},
		{"viewer leaves before fold", []step{{"poll", true}, {"remove", true}, {"subscribe", true}, {"unsubscribe", true}, {"fold", false}}},
		{"viewer joins after fold", []step{{"poll", true}, {"remove", true}, {"fold", false}, {"subscribe", false}, {"disconnect", false}}},
		{"viewer present at removal, then leaves before fold", []step{{"subscribe", true}, {"poll", true}, {"remove", true}, {"disconnect", true}, {"fold", false}}},
		{"readmitted before fold", []step{{"poll", true}, {"remove", true}, {"subscribe", true}, {"admit", true}, {"fold", true}, {"disconnect", true}, {"remove", false}}},
		{"readmitted after fold", []step{{"poll", true}, {"remove", true}, {"subscribe", true}, {"fold", true}, {"admit", true}, {"unsubscribe", true}, {"remove", false}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const server = "managed"
			hub := newSSEHub(&operatorQueueSessionFetcher{result: []sessions.ProjectSession{{Name: "observed"}}}, nil, nil, nil)
			managed := map[string]bool{server: true}
			hub.updateManagedServers(managed, nil)
			runTestPollUnit(t, hub, server)
			foldTestPollResults(hub)
			hub.broadcastSessionOrder(server, []string{"observed"})
			viewer := newTestStateConn(hub, "viewer", 16)
			for _, next := range tc.steps {
				switch next.event {
				case "subscribe":
					hub.stateSubscribe(viewer, clientMsg{Op: opSubscribe, Kind: kindServer, Key: server, Req: 1})
				case "unsubscribe":
					hub.stateUnsubscribe(viewer, clientMsg{Op: opUnsubscribe, Kind: kindServer, Key: server})
				case "disconnect":
					hub.dropStateConn(viewer)
				case "poll":
					runTestPollUnit(t, hub, server)
				case "fold":
					foldTestPollResults(hub)
				case "admit":
					hub.updateManagedServers(managed, nil)
				case "remove":
					hub.updateManagedServers(nil, nil)
				}
				hub.mu.RLock()
				cached := hub.cache[server] != nil
				replay := hub.previousJSON[server] != ""
				order := hub.previousOrderJSON[server] != ""
				hub.mu.RUnlock()
				if cached != next.cached || replay != next.cached || order != next.cached {
					t.Fatalf("after %s, cache=%t replay=%t order=%t, want all %t", next.event, cached, replay, order, next.cached)
				}
			}
		})
	}
}

// A gone fetch reaps headless state and requests a fresh probe before another
// dispatch. A dead socket leaves membership and a later server can rejoin.
func TestSSEManagedSocketGoneAndReadmission(t *testing.T) {
	const server = "managed"
	t.Setenv(tmux.ServerAllowlistEnv, server)
	initial := []sessions.ProjectSession{{Name: "original", Windows: []tmux.WindowInfo{
		*autoWin("@1", tmux.AgentStateActive),
		{WindowID: "@2", Name: "waiting-window", AgentState: tmux.AgentStateWaiting},
	}}}
	fetcher := &operatorQueueSessionFetcher{result: initial}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = 25 * time.Millisecond
	source := newTestSocketInventory(server)
	var live atomic.Bool
	live.Store(true)
	var probes atomic.Int64
	entered, release := make(chan struct{}), make(chan struct{})
	probe := func(ctx context.Context, _ string) (bool, error) {
		if probes.Add(1) == 2 {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
				return false, ctx.Err()
			}
		}
		if !live.Load() {
			return false, errors.New("no server running")
		}
		return true, nil
	}
	startTestMembership(t, hub, source, probe, time.Hour)
	startTestPoll(t, hub)
	waitForHubSnapshot(t, hub, server, "original")
	assertHeadlessState := func(want bool) {
		t.Helper()
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		queued, _ := operatorQueueState(hub.operatorQueue, server)
		hub.waitingPush.mu.Lock()
		waiting := len(hub.waitingPush.episodes)
		hub.waitingPush.mu.Unlock()
		hub.autoName.mu.Lock()
		naming := len(hub.autoName.prev)
		hub.autoName.mu.Unlock()
		if (hub.cache[server] != nil) != want || (hub.previousJSON[server] != "") != want ||
			(hub.previousOrderJSON[server] != "") != want || (len(queued) != 0) != want ||
			(waiting != 0) != want || (naming != 0) != want {
			t.Fatalf("cached state or tracker state present unexpectedly (want present = %t)", want)
		}
	}
	if err := hub.operatorQueue.enqueue(server, queuedOperatorRequest{template: "fix-tab-name", windowID: "@1"}); err != nil {
		t.Fatal(err)
	}
	hub.broadcastSessionOrder(server, []string{"original"})
	assertHeadlessState(true)

	live.Store(false)
	fetcher.setResult(nil, errors.New("no server running"))
	hub.wake(server)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("the gone fold did not request an immediate probe")
	}
	assertHeadlessState(false)
	hub.mu.RLock()
	stillManaged := hub.managedServers[server]
	hub.mu.RUnlock()
	if !stillManaged || hub.claimPollUnit(server) {
		t.Fatal("the fold must keep membership while pausing dispatch for the probe")
	}
	calls := fetcher.callCount()
	time.Sleep(3 * hub.safetyInterval)
	if fetcher.callCount() != calls {
		t.Fatal("the server was fetched again while the probe was blocked")
	}
	close(release)
	waitForCond(t, "probe removed the dead server", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return !hub.managedServers[server] && !hub.awaitingManagedProbe[server]
	})
	time.Sleep(3 * hub.safetyInterval)
	if fetcher.callCount() != calls || probes.Load() != 2 {
		t.Fatal("the stale socket was probed again at poll cadence")
	}

	source.set(server, false)
	fetcher.setResult([]sessions.ProjectSession{{Name: "replacement"}}, nil)
	live.Store(true)
	source.set(server, true)
	waitForHubSnapshot(t, hub, server, "replacement")
}

// A gone result produced before a name is admitted reaps the hub state while
// preserving the live membership. A probe already underway cannot resume it.
func TestSSEStaleGonePreservesManagedMembership(t *testing.T) {
	const server = "managed"
	t.Setenv(tmux.ServerAllowlistEnv, server)
	fetcher := &operatorQueueSessionFetcher{err: errors.New("no server running")}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = time.Hour
	source := newTestSocketInventory()
	var probes atomic.Int64
	beforeFold, finishOldProbe := make(chan struct{}), make(chan struct{})
	afterFold, finishNewProbe := make(chan struct{}), make(chan struct{})
	probe := func(ctx context.Context, _ string) (bool, error) {
		switch probes.Add(1) {
		case 2:
			close(beforeFold)
			select {
			case <-finishOldProbe:
			case <-ctx.Done():
				return false, ctx.Err()
			}
		case 3:
			close(afterFold)
			select {
			case <-finishNewProbe:
			case <-ctx.Done():
				return false, ctx.Err()
			}
		}
		return true, nil
	}
	startTestMembership(t, hub, source, probe, time.Hour)
	viewer := newTestStateConn(hub, "viewer", 16)
	hub.stateSubscribe(viewer, clientMsg{Op: opSubscribe, Kind: kindServer, Key: server, Req: 1})
	runTestPollUnit(t, hub, server)
	fetcher.setResult([]sessions.ProjectSession{{Name: "live"}}, nil)
	source.set(server, true)
	waitForCond(t, "managed admission before the gone fold", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return hub.managedServers[server]
	})
	hub.refreshManagedSocket(server)
	select {
	case <-beforeFold:
	case <-time.After(time.Second):
		t.Fatal("probe did not start before the fold")
	}
	foldTestPollResults(hub)
	waitForEvent(t, viewer.ch, "event: server-gone", "", time.Second)
	close(finishOldProbe)
	select {
	case <-afterFold:
	case <-time.After(time.Second):
		t.Fatal("the gone fold did not schedule a new watcher pass")
	}
	hub.mu.RLock()
	stillManaged := hub.managedServers[server]
	hub.mu.RUnlock()
	if !stillManaged || hub.pollSet()[server] {
		t.Fatal("the live name must stay managed and paused until the new probe finishes")
	}
	startTestPoll(t, hub)
	close(finishNewProbe)
	waitForHubSnapshot(t, hub, server, "live")
}

// A completed unit owns its server until the result folds. A new observation
// cannot create tracker state that the predecessor's retain sweep would clear.
func TestSSEPollClaimHeldThroughFold(t *testing.T) {
	hub := newSSEHub(&countingSessionFetcher{}, nil, nil, nil)
	hub.updateManagedServers(map[string]bool{"managed": true}, nil)
	runTestPollUnit(t, hub, "managed")
	if hub.claimPollUnit("managed") {
		t.Fatal("a second poll acquired the server before the first result folded")
	}

	hub.mu.Lock()
	_, observed, _ := hub.foldPollResults()
	hub.mu.Unlock()
	if _, ok := observed["managed"]; !ok || !hub.claimPollUnit("managed") {
		t.Fatal("fold did not release the completed observation's claim")
	}
}

// A stale rk-daemon socket must fail the live managed probe and still produce
// a gone poll result while ordinary session readers get an empty list.
func TestSSEProductionFetchReapsStaleSocket(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is unavailable")
	}
	socketRoot, err := os.MkdirTemp("", "rk-sse")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(socketRoot) })
	t.Setenv("TMUX_TMPDIR", socketRoot)
	if err := os.MkdirAll(tmux.SocketDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	const server = "rk-daemon"
	t.Setenv(tmux.ServerAllowlistEnv, server)
	path := filepath.Join(tmux.SocketDir(), server)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	fetcher := &prodSessionFetcher{}
	if got, err := fetcher.FetchSessions(t.Context(), server); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("ordinary fetch = %v, %v, want an empty successful snapshot", got, err)
	}
	if managed, err := tmux.IsLiveManagedServer(t.Context(), server); managed || !tmux.IsServerGone(err) {
		t.Fatalf("live managed probe = %t, %v, want server gone", managed, err)
	}
	hub := newSSEHub(fetcher, nil, nil, nil)
	viewer := newTestStateConn(hub, "viewer", 16)
	hub.stateSubscribe(viewer, clientMsg{Op: opSubscribe, Kind: kindServer, Key: server, Req: 1})
	runTestPollUnit(t, hub, server)
	foldTestPollResults(hub)
	waitForEvent(t, viewer.ch, "event: server-gone", "", time.Second)
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("expected the stale socket path to survive the reap: %v", err)
	}
}

// A gone fetch detaches a viewer of a test server without requesting a
// membership re-probe for the client-only name.
func TestSSEUnwatchedTestSocketStillReapsOnGone(t *testing.T) {
	const name = "rk-test-client"
	fetcher := &operatorQueueSessionFetcher{result: []sessions.ProjectSession{{Name: "live"}}}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.orderFetcher = &stubOrderFetcher{}
	viewer := newTestStateConn(hub, "viewer", 16)
	hub.stateSubscribe(viewer, clientMsg{Op: opSubscribe, Kind: kindServer, Key: name, Req: 1})
	runTestPollUnit(t, hub, name)
	foldTestPollResults(hub)
	drainFrames(viewer.ch)

	fetcher.setResult(nil, errors.New("no server running"))
	if !hub.claimPollUnit(name) {
		t.Fatal("could not claim the test server for its gone fetch")
	}
	hub.runPollUnit(t.Context(), name, true)
	foldTestPollResults(hub)
	waitForEvent(t, viewer.ch, "event: server-gone", "", time.Second)
	if hub.pollSet()[name] || viewer.subs[name] != nil || hub.cache[name] != nil || len(hub.managedRefresh) != 0 {
		t.Fatal("dead client-only socket was not reaped independently of membership")
	}
}

// A daemon with more managed servers than the fan-out limit observes the
// remaining servers as slots free up, with no viewer or timer wake required.
func TestSSEManagedStartupExceedsConcurrencyLimit(t *testing.T) {
	hub := newSSEHub(&countingSessionFetcher{}, nil, nil, nil)
	hub.safetyInterval = time.Hour
	startTestPoll(t, hub)
	sockets := make(map[string]bool)
	for i := 1; i <= 2*ssePollConcurrency+1; i++ {
		sockets[fmt.Sprintf("managed-%d", i)] = true
	}
	hub.updateManagedServers(sockets, nil)
	waitForCond(t, "startup snapshots across all batches", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return len(hub.previousJSON) == len(sockets)
	})
}

// A single safety tick eventually observes every server even when the set
// exceeds the fan-out limit and there are no explicit wakes or subscribers.
func TestSSEManagedSafetyTickExceedsConcurrencyLimit(t *testing.T) {
	fetcher := newBlockingSessionFetcher([]sessions.ProjectSession{})
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = 2 * sseCacheTTL
	sockets := make(map[string]bool)
	for i := 1; i <= 2*ssePollConcurrency+1; i++ {
		sockets[fmt.Sprintf("managed-%d", i)] = true
	}
	hub.updateManagedServers(sockets, nil)
	startTestPoll(t, hub)
	waitForCond(t, "every server polled on the first safety tick", 3*hub.safetyInterval/2, func() bool {
		fetcher.mu.Lock()
		defer fetcher.mu.Unlock()
		for name := range sockets {
			if fetcher.calls[name] < 2 {
				return false
			}
		}
		return true
	})
}

// With zero viewers ever connected, the same two observations produce a
// sustained-waiting push, a busy-to-idle auto-name, and an idle queue drain.
func TestSSEHeadlessManagedTrackersAdvance(t *testing.T) {
	snapshot := func(subject, operator tmux.AgentState) []sessions.ProjectSession {
		return []sessions.ProjectSession{{Name: string(subject), Windows: []tmux.WindowInfo{
			*autoWin("@1", subject),
			*autoOp(operator),
			{WindowID: "@2", Name: "waiting-window", AgentState: tmux.AgentStateWaiting},
		}}}
	}
	fetcher := &operatorQueueSessionFetcher{result: snapshot(tmux.AgentStateActive, tmux.AgentStateActive)}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = time.Hour
	pushed, named, drained := make(chan string, 1), make(chan string, 1), make(chan string, 1)
	var ticks atomic.Int64
	clock := func() time.Time { return time.Unix(1_000_000+ticks.Load(), 0) }
	hub.waitingPush.now = clock
	hub.waitingPush.notify = func(_ context.Context, title, _, _ string) error {
		pushed <- title
		return nil
	}
	hub.autoName.now = clock
	hub.autoName.deliver = func(_ context.Context, _ string, subject, _ *tmux.WindowInfo) error {
		named <- subject.WindowID
		return nil
	}
	hub.operatorQueue.now = clock
	hub.operatorQueue.deliver = func(_ context.Context, _ string, request queuedOperatorRequest) error {
		drained <- request.windowID
		return nil
	}
	startTestPoll(t, hub)
	hub.updateManagedServers(map[string]bool{"managed": true}, nil)
	waitForHubSnapshot(t, hub, "managed", "active")
	if err := hub.operatorQueue.enqueue("managed", queuedOperatorRequest{template: "fix-tab-name", windowID: "@1"}); err != nil {
		t.Fatal(err)
	}

	ticks.Store(int64(waitingPushSustain/time.Second) + 1)
	fetcher.setResult(snapshot(tmux.AgentStateIdle, tmux.AgentStateIdle), nil)
	hub.wake("managed")
	for _, event := range []struct {
		name string
		got  <-chan string
		want string
	}{
		{"waiting push", pushed, "waiting-window"},
		{"auto-name", named, "@1"},
		{"operator queue", drained, "@1"},
	} {
		select {
		case got := <-event.got:
			if got != event.want {
				t.Errorf("%s = %q, want %q", event.name, got, event.want)
			}
		case <-time.After(time.Second):
			t.Errorf("no %s from headless observation", event.name)
		}
	}
}

// Subscribing and unsubscribing to a managed server leave its event-driven
// fetch schedule alone. Bumps still drive fetches in both viewer states.
func TestSSEManagedCadenceUnaffectedByViewers(t *testing.T) {
	fetcher := &operatorQueueSessionFetcher{result: []sessions.ProjectSession{{Name: "headless"}}}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = time.Hour
	hub.orderFetcher = &stubOrderFetcher{}
	sub := newStubSubscriber()
	hub.subscriber = sub
	startTestPoll(t, hub)
	hub.updateManagedServers(map[string]bool{"managed": true}, nil)
	waitForHubSnapshot(t, hub, "managed", "headless")

	c := &sseClient{ch: make(chan hubEvent, 16), server: "managed"}
	for _, step := range []struct {
		name  string
		churn func()
	}{
		{"viewed", func() { hub.addClient(c) }},
		{"headless again", func() { hub.removeClient(c) }},
	} {
		calls := fetcher.callCount()
		step.churn()
		if !hub.pollSet()["managed"] {
			t.Fatal("managed server left the poll set during viewer churn")
		}
		time.Sleep(80 * time.Millisecond)
		if got := fetcher.callCount(); got != calls {
			t.Fatalf("%s caused a fetch without any wake: %d → %d", step.name, calls, got)
		}
		fetcher.setResult([]sessions.ProjectSession{{Name: step.name}}, nil)
		sub.Bump("managed")
		waitForHubSnapshot(t, hub, "managed", step.name)
		if got := fetcher.callCount(); got != calls+1 {
			t.Fatalf("%s produced %d fetches for one bump", step.name, got-calls)
		}
	}
}

// Empty waits have no safety timer even with a short configured test interval.
func TestSSEEmptyPollSetParks(t *testing.T) {
	hub := newSSEHub(&slowSessionFetcher{}, nil, nil, nil)
	hub.safetyInterval = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		hub.waitForNext(ctx, nil, nil, nil)
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("empty poll set woke without a signal")
	case <-time.After(50 * time.Millisecond):
	}
	hub.wakeMembership()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("membership did not unpark the empty poll set")
	}
}

type blockedQueueExpiryLog struct {
	entered chan struct{}
	release chan struct{}
}

func (w blockedQueueExpiryLog) Write(b []byte) (int, error) {
	if strings.Contains(string(b), "operator queue request expired") && strings.Contains(string(b), "server=blocked-expiry") {
		close(w.entered)
		<-w.release
	}
	return len(b), nil
}

// A poll blocked writing a queue-expiry debug log leaves hub reads available.
func TestSSEQueueExpiryLogDoesNotHoldHubLock(t *testing.T) {
	const server = "blocked-expiry"
	hub := newSSEHub(&countingSessionFetcher{}, nil, nil, nil)
	hub.updateManagedServers(map[string]bool{server: true}, nil)
	now := time.Unix(1_000_000, 0)
	hub.operatorQueue.now = func() time.Time { return now }
	if err := hub.operatorQueue.enqueue(server, queuedOperatorRequest{template: "fix-tab-name", windowID: "@1"}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(operatorQueueTTL + time.Second)

	w := blockedQueueExpiryLog{entered: make(chan struct{}), release: make(chan struct{})}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug})))
	done := make(chan struct{})
	go func() {
		defer close(done)
		hub.pollServerUnit(t.Context(), server, false)
	}()
	t.Cleanup(func() {
		close(w.release)
		<-done
		slog.SetDefault(previous)
	})
	select {
	case <-w.entered:
	case <-time.After(time.Second):
		t.Fatal("poll did not reach the blocked queue expiry log")
	}
	read := make(chan bool, 1)
	go func() { read <- hub.pollSet()[server] }()
	select {
	case eligible := <-read:
		if !eligible {
			t.Fatal("managed server absent from poll set")
		}
	case <-time.After(time.Second):
		t.Fatal("queue expiry logging blocked the hub read")
	}
}

// A quiet, headlessly observed server delivers saved order after the first
// subscribe ack without waiting for or causing another session observation.
func TestSSEFirstManagedViewerBootstrapsOrderImmediately(t *testing.T) {
	const server = "managed"
	fetcher := &operatorQueueSessionFetcher{result: []sessions.ProjectSession{{Name: "headless"}}}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = time.Hour
	hub.orderFetcher = &stubOrderFetcher{orders: map[string][]string{server: {"saved", "order"}}}
	hub.subscriber = newStubSubscriber()
	hub.updateManagedServers(map[string]bool{server: true}, nil)
	startTestPoll(t, hub)
	waitForHubSnapshot(t, hub, server, "headless")
	waitForCond(t, "headless observation folded", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return !hub.pollInFlight[server]
	})
	before := fetcher.callCount()
	viewer := newTestStateConn(hub, "viewer", 16)
	hub.stateSubscribe(viewer, clientMsg{Op: opSubscribe, Kind: kindServer, Key: server, Req: 1})
	waitForEvent(t, viewer.ch, "event: sessions", "headless", time.Second)
	select {
	case ev := <-viewer.ch:
		ack := decodeEnvelopes([][]byte{ev.renderEnvelope()})
		if len(ack) != 1 || rawStr(ack[0], "op") != "ack" {
			t.Fatalf("expected the subscription ack before order, got %s", ev.renderEnvelope())
		}
	case <-time.After(time.Second):
		t.Fatal("first viewer did not receive its ack")
	}
	waitForEvent(t, viewer.ch, "event: session-order", `["saved","order"]`, time.Second)
	if got := fetcher.callCount(); got != before {
		t.Fatalf("order bootstrap caused another session fetch: %d → %d", before, got)
	}
}

type blockingViewerOrders struct {
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	active  int
	peak    int
}

func (f *blockingViewerOrders) GetSessionOrder(ctx context.Context, server string) ([]string, error) {
	f.mu.Lock()
	f.active++
	f.peak = max(f.peak, f.active)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	f.started <- struct{}{}
	select {
	case <-f.release:
		return []string{server}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// One dashboard subscribing to many headless servers gets a bounded queue of
// order reads, while an unrelated session fetch can still claim a poll slot.
func TestSSEFirstViewerOrderReadsUseSeparateBoundedSlots(t *testing.T) {
	const headless = "headless"
	const serverCount = 2 * sseViewerOrderConcurrency
	fetcher := &operatorQueueSessionFetcher{result: []sessions.ProjectSession{{Name: "initial"}}}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = time.Hour
	hub.subscriber = newStubSubscriber()
	order := &blockingViewerOrders{started: make(chan struct{}, serverCount), release: make(chan struct{})}
	hub.orderFetcher = order
	releaseOrders := sync.OnceFunc(func() { close(order.release) })
	t.Cleanup(releaseOrders)

	managed := map[string]bool{headless: true}
	var servers []string
	for i := range serverCount {
		server := fmt.Sprintf("managed-%d", i)
		servers = append(servers, server)
		managed[server] = true
	}
	hub.updateManagedServers(managed, nil)
	startTestPoll(t, hub)
	waitForCond(t, "all initial observations folded", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return len(hub.previousJSON) == len(managed) && len(hub.pollInFlight) == 0
	})
	before := fetcher.callCount()
	viewer := newTestStateConn(hub, "dashboard", 4*serverCount)
	for i, server := range servers {
		hub.stateSubscribe(viewer, clientMsg{Op: opSubscribe, Kind: kindServer, Key: server, Req: int64(i + 1)})
	}
	for range sseViewerOrderConcurrency {
		select {
		case <-order.started:
		case <-time.After(time.Second):
			t.Fatal("first-viewer order slots did not fill")
		}
	}
	if got := fetcher.callCount(); got != before {
		t.Fatalf("subscriptions caused additional session fetches: %d → %d", before, got)
	}
	fetcher.setResult([]sessions.ProjectSession{{Name: "fresh"}}, nil)
	hub.wake(headless)
	waitForHubSnapshot(t, hub, headless, "fresh")
	select {
	case <-order.started:
		t.Fatal("an order read exceeded the cap while the other reads were blocked")
	case <-time.After(40 * time.Millisecond):
	}
	releaseOrders()
	for range serverCount {
		waitForEvent(t, viewer.ch, "event: session-order", "", time.Second)
	}
	order.mu.Lock()
	peak := order.peak
	order.mu.Unlock()
	if peak != sseViewerOrderConcurrency {
		t.Fatalf("peak concurrent viewer order reads = %d, want %d", peak, sseViewerOrderConcurrency)
	}
}

// The first viewer receives state observed headlessly, and no headless
// observation captured panes or bootstrapped viewer session order.
func TestSSEManagedHeadlessReplay(t *testing.T) {
	fetcher := &operatorQueueSessionFetcher{result: []sessions.ProjectSession{{Name: "first"}}}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = time.Hour
	order := &stubOrderFetcher{}
	hub.orderFetcher = order
	var captures atomic.Int64
	hub.captureFn = func(tmux.WindowInfo, string) (string, bool) {
		captures.Add(1)
		return "preview", true
	}
	startTestPoll(t, hub)
	hub.updateManagedServers(map[string]bool{"managed": true}, nil)
	waitForHubSnapshot(t, hub, "managed", "first")

	fetcher.setResult([]sessions.ProjectSession{{Name: "current", Windows: []tmux.WindowInfo{{WindowID: "@1"}}}}, nil)
	hub.wake("managed")
	waitForHubSnapshot(t, hub, "managed", "current")
	waitForCond(t, "headless unit completed", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return !hub.pollInFlight["managed"]
	})
	order.mu.Lock()
	orderCalls := order.calls
	order.mu.Unlock()
	if captures.Load() != 0 || orderCalls != 0 {
		t.Fatalf("headless work captured %d previews and fetched %d orders", captures.Load(), orderCalls)
	}

	sc := newTestStateConn(hub, "viewer", 16)
	hub.stateSubscribe(sc, clientMsg{Op: opSubscribe, Kind: kindServer, Key: "managed", Req: 1})
	for _, frame := range decodeEnvelopes(drainFrames(sc.ch)) {
		if rawStr(frame, "op") == "ack" && strings.Contains(string(frame["snapshot"]), `"name":"current"`) {
			return
		}
	}
	t.Fatal("first viewer did not receive current sessions in its ack")
}

func waitForHubSnapshot(t *testing.T, hub *sseHub, server, name string) {
	t.Helper()
	waitForCond(t, "snapshot "+name, 2*time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return strings.Contains(hub.previousJSON[server], `"name":"`+name+`"`)
	})
}

func runTestPollUnit(t *testing.T, hub *sseHub, server string) {
	t.Helper()
	if !hub.claimPollUnit(server) {
		t.Fatalf("could not claim %q", server)
	}
	hub.runPollUnit(t.Context(), server, false)
}

func foldTestPollResults(hub *sseHub) {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	hub.foldPollResults()
}
