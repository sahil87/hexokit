package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rk/internal/sessions"
	"rk/internal/tmux"
)

type testSocketInventory struct {
	mu      sync.Mutex
	sockets map[string]uint64
	changed chan struct{}
}

func (s *testSocketInventory) SocketInventory() (map[string]uint64, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.sockets), s.changed
}

func (s *testSocketInventory) add(name string, id uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sockets[name] = id
	close(s.changed)
	s.changed = make(chan struct{})
}

// Existing and new sockets become eligible once marked. A failed mark read
// preserves the last known classification for the same socket identity.
func TestSSEManagedSocketDiscovery(t *testing.T) {
	t.Setenv(tmux.ServerAllowlistEnv, "managed,external,new,bad name,rk-test-excluded")
	source := &testSocketInventory{
		sockets: map[string]uint64{"managed": 1, "external": 2, "restricted": 3, "bad name": 4, "rk-test-excluded": 5},
		changed: make(chan struct{}),
	}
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
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		hub.watchManagedSockets(ctx, source, check, 20*time.Millisecond)
	}()
	t.Cleanup(func() { cancel(); <-done })

	waitForCond(t, "managed server discovered", time.Second, func() bool {
		return maps.Equal(hub.pollSet(), map[string]bool{"managed": true})
	})
	failRead.Store(true)
	adopted.Store(true)
	waitForCond(t, "adoption of an existing socket", time.Second, func() bool {
		return maps.Equal(hub.pollSet(), map[string]bool{"managed": true, "external": true})
	})
	source.add("new", 6)
	waitForCond(t, "new managed socket discovered", time.Second, func() bool {
		return maps.Equal(hub.pollSet(), map[string]bool{"managed": true, "external": true, "new": true})
	})
	select {
	case name := <-unexpected:
		t.Fatalf("managed probe reached excluded socket %q", name)
	default:
	}
}

// A failed incarnation is reaped headlessly and ignored until the socket
// changes identity. Removal also reaps a healthy server without a fetch error.
func TestSSEManagedSocketGoneAndReplacement(t *testing.T) {
	fetcher := &operatorQueueSessionFetcher{result: []sessions.ProjectSession{{Name: "original"}}}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = 30 * time.Millisecond
	startTestPoll(t, hub)
	first := map[string]uint64{"managed": 1}
	hub.updateManagedSockets(first, first)
	waitForHubSnapshot(t, hub, "managed", "original")

	fetcher.setResult(nil, errors.New("no server running"))
	hub.wakeAll()
	waitForCond(t, "headless gone reap", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return hub.goneSockets["managed"] == 1 && hub.previousJSON["managed"] == ""
	})
	calls := fetcher.callCount()
	hub.updateManagedSockets(first, first)
	hub.wakeAll()
	time.Sleep(120 * time.Millisecond)
	if got := fetcher.callCount(); got != calls {
		t.Fatalf("dead incarnation fetched again: %d → %d", calls, got)
	}

	fetcher.setResult([]sessions.ProjectSession{{Name: "replacement"}}, nil)
	replacement := map[string]uint64{"managed": 2}
	hub.updateManagedSockets(replacement, replacement)
	waitForHubSnapshot(t, hub, "managed", "replacement")

	hub.updateManagedSockets(nil, map[string]uint64{})
	waitForCond(t, "headless socket removal reap", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return hub.previousJSON["managed"] == "" && !hub.inPollSetLocked("managed")
	})
}

// A socket replacement waits for the old unit to fold before observing the
// replacement, even if the old unit eventually reports a successful fetch.
func TestSSEManagedSocketReplacedDuringFetch(t *testing.T) {
	fetcher := &midFlightFetcher{
		entered:  make(chan struct{}),
		release:  make(chan struct{}),
		baseline: []sessions.ProjectSession{{Name: "original"}},
		changed:  []sessions.ProjectSession{{Name: "replacement"}},
	}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.safetyInterval = time.Hour
	startTestPoll(t, hub)
	release := sync.OnceFunc(func() { close(fetcher.release) })
	t.Cleanup(release)

	first := map[string]uint64{"managed": 1}
	hub.updateManagedSockets(first, first)
	waitForHubSnapshot(t, hub, "managed", "original")
	hub.wake("managed")
	select {
	case <-fetcher.entered:
	case <-time.After(time.Second):
		t.Fatal("second fetch did not start")
	}

	replacement := map[string]uint64{"managed": 2}
	hub.updateManagedSockets(replacement, replacement)
	if hub.pollSet()["managed"] {
		t.Fatal("replacement eligible before the old unit folded")
	}
	release()
	waitForHubSnapshot(t, hub, "managed", "replacement")
}

// A daemon with more managed servers than the fan-out limit observes the
// remaining servers as slots free up, with no viewer or timer wake required.
func TestSSEManagedStartupExceedsConcurrencyLimit(t *testing.T) {
	hub := newSSEHub(&countingSessionFetcher{}, nil, nil, nil)
	hub.safetyInterval = time.Hour
	startTestPoll(t, hub)
	sockets := make(map[string]uint64)
	for i := 1; i <= 2*ssePollConcurrency+1; i++ {
		sockets[fmt.Sprintf("managed-%d", i)] = uint64(i)
	}
	hub.updateManagedSockets(sockets, sockets)
	waitForCond(t, "startup snapshots across all batches", time.Second, func() bool {
		hub.mu.RLock()
		defer hub.mu.RUnlock()
		return len(hub.previousJSON) == len(sockets)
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
	if err := hub.operatorQueue.enqueue("managed", queuedOperatorRequest{template: "fix-tab-name", windowID: "@1"}); err != nil {
		t.Fatal(err)
	}
	startTestPoll(t, hub)
	sockets := map[string]uint64{"managed": 1}
	hub.updateManagedSockets(sockets, sockets)
	waitForHubSnapshot(t, hub, "managed", "active")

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
	sockets := map[string]uint64{"managed": 1}
	hub.updateManagedSockets(sockets, sockets)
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
	sockets := map[string]uint64{"managed": 1}
	hub.updateManagedSockets(sockets, sockets)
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
