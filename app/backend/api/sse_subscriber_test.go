package api

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hexokit/internal/sessions"
	"hexokit/internal/tmux"
)

// stubSubscriber is a test WindowChangeSubscriber: callers manually advance
// per-server generation via Bump(), which closes the wait channel of any
// outstanding Wait callers.
type stubSubscriber struct {
	mu      sync.Mutex
	gen     map[string]int64
	waiters map[string][]chan struct{}
}

func newStubSubscriber() *stubSubscriber {
	return &stubSubscriber{
		gen:     map[string]int64{},
		waiters: map[string][]chan struct{}{},
	}
}

func (s *stubSubscriber) Generation(server string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen[server]
}

func (s *stubSubscriber) Wait(server string, after int64) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gen[server] > after {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	w := make(chan struct{})
	s.waiters[server] = append(s.waiters[server], w)
	return w
}

// Covers always reports true: the stub models a control-covered server (Bump
// wakes its Wait channel event-driven), so the hub may use the long safety
// interval. Tests that need the uncovered fast-poll path use neverSubscriber.
func (s *stubSubscriber) Covers(string) bool { return true }

func (s *stubSubscriber) Bump(server string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gen[server]++
	for _, w := range s.waiters[server] {
		close(w)
	}
	s.waiters[server] = nil
}

// fetchTracker counts FetchSessions calls per server. We use it to assert
// that a Bump on the subscriber wakes the poll loop sooner than the
// safety-net ticker would.
type fetchTracker struct {
	mu     sync.Mutex
	count  atomic.Int64
	result map[string][]sessions.ProjectSession
}

func (f *fetchTracker) FetchSessions(ctx context.Context, server string) ([]sessions.ProjectSession, error) {
	f.count.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.result[server], nil
}

// TestSSE_EventDrivenWakesOnSubscriberBump verifies that when a subscriber is
// wired and a Bump fires, the SSE loop snapshots+broadcasts sooner than the
// safety-net cadence would.
func TestSSE_EventDrivenWakesOnSubscriberBump(t *testing.T) {
	sub := newStubSubscriber()
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{
			"kits": {{
				Name: "s1",
				Windows: []tmux.WindowInfo{
					{Index: 0, Name: "w0", IsActiveWindow: true},
				},
			}},
		},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.subscriber = sub
	hub.safetyInterval = 5 * time.Second // long enough that the test
	// would clearly fail if it had to wait for the timer.

	client := &sseClient{ch: make(chan hubEvent, 8), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })

	// Drain the bootstrap snapshot.
	select {
	case <-client.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("no bootstrap snapshot delivered")
	}

	// Drain initial board bootstrap if pending.
	drainDeadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(drainDeadline) {
		select {
		case <-client.ch:
		default:
			time.Sleep(20 * time.Millisecond)
		}
	}

	prevFetches := tracker.count.Load()

	// Change the result and bump — loop should wake and broadcast.
	tracker.mu.Lock()
	tracker.result["kits"] = []sessions.ProjectSession{{
		Name: "s1",
		Windows: []tmux.WindowInfo{
			{Index: 0, Name: "w0", IsActiveWindow: false},
			{Index: 1, Name: "w1", IsActiveWindow: true},
		},
	}}
	tracker.mu.Unlock()

	// Give the loop a moment to enter waitForNext before bumping.
	time.Sleep(50 * time.Millisecond)
	bumpTime := time.Now()
	sub.Bump("kits")

	// Look for a fresh `event: sessions` payload that includes w1. Skip
	// any metrics or heartbeat events.
	deadline := time.After(2 * time.Second)
	var got string
	var allReceived []string
loop:
	for {
		select {
		case b := <-client.ch:
			got = b.String()
			allReceived = append(allReceived, got)
			if strings.Contains(got, "event: sessions") && strings.Contains(got, "\"w1\"") {
				break loop
			}
		case <-deadline:
			t.Fatalf("never observed event-driven snapshot containing w1 (received %d events: %v, fetches: %d→%d, gen: %d)",
				len(allReceived), allReceived, prevFetches, tracker.count.Load(), sub.Generation("kits"))
		}
	}

	elapsed := time.Since(bumpTime)
	if elapsed > 1*time.Second {
		t.Errorf("event-driven snapshot took %v (want sub-second when subscriber bumps)", elapsed)
	}
}

// TestSSE_SafetyTickerFiresWithoutSubscriber verifies the legacy fallback:
// no subscriber means snapshots are driven by the timer alone.
func TestSSE_SafetyTickerFiresWithoutSubscriber(t *testing.T) {
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{
			"kits": {{Name: "s1"}},
		},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.safetyInterval = 50 * time.Millisecond

	client := &sseClient{ch: make(chan hubEvent, 16), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })

	// Drain bootstrap.
	select {
	case <-client.ch:
	case <-time.After(time.Second):
		t.Fatal("no bootstrap")
	}

	// Mutate the result and wait for the ticker to deliver an updated
	// payload.
	tracker.mu.Lock()
	tracker.result["kits"] = []sessions.ProjectSession{{Name: "s1"}, {Name: "s2"}}
	tracker.mu.Unlock()

	deadline := time.After(1 * time.Second)
	for {
		select {
		case b := <-client.ch:
			if strings.Contains(b.String(), "s2") {
				return
			}
		case <-deadline:
			t.Fatalf("never observed ticker-driven snapshot containing s2")
		}
	}
}

// neverSubscriber is a WindowChangeSubscriber whose Wait channel never closes
// for any server — models the PTY-unavailable case where supervisorSubscriber
// has no Client for the requested socket. The SSE loop MUST fall through to
// the safety-net timer rather than spinning on a pre-closed channel.
type neverSubscriber struct{}

func (neverSubscriber) Generation(string) int64 { return 0 }
func (neverSubscriber) Wait(string, int64) <-chan struct{} {
	// Fresh never-closing channel per call so the loop's repeat invocations
	// each get a distinct channel object.
	return make(chan struct{})
}

// Covers reports false: neverSubscriber models the no-Client case, so every
// server is uncovered and the hub must use the fast safety cadence.
func (neverSubscriber) Covers(string) bool { return false }

// TestSSE_PTYUnavailableDoesNotBusyLoop is the regression test for the
// PTY-unavailable busy-loop fix: when the WindowChangeSubscriber returns a
// never-closing Wait channel for a server (because Get(server) returned nil),
// the SSE poll loop MUST honor the safety-net cadence rather than spinning
// on FetchSessions every loop iteration.
func TestSSE_PTYUnavailableDoesNotBusyLoop(t *testing.T) {
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{
			"kits": {{Name: "s1"}},
		},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.subscriber = neverSubscriber{}
	// 200ms safety interval so a healthy loop ticks ~5 times per second;
	// a busy-loop would call FetchSessions hundreds of times in 250ms.
	hub.safetyInterval = 200 * time.Millisecond

	client := &sseClient{ch: make(chan hubEvent, 32), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })

	// Drain bootstrap.
	select {
	case <-client.ch:
	case <-time.After(time.Second):
		t.Fatal("no bootstrap snapshot delivered")
	}

	// Snapshot the fetch count, then wait one safety interval + slack and
	// re-check. A correct loop will fetch ~1-2 times in 250ms (one
	// post-bootstrap tick at most). A busy-loop would fetch many tens or
	// hundreds of times.
	start := tracker.count.Load()
	time.Sleep(250 * time.Millisecond)
	got := tracker.count.Load() - start

	if got > 5 {
		t.Errorf("FetchSessions called %d times in 250ms — looks like a busy-loop (want <= 5 when safety interval is 200ms)", got)
	}
}

// TestSSE_WaitForNextDoesNotLeakGoroutines is the regression test for the
// goroutine leak in waitForNext: the previous implementation spawned a
// goroutine that blocked on timer.C and was abandoned when a subscriber
// fired first. We verify the goroutine count does not grow unboundedly when
// the subscriber wins the race repeatedly.
func TestSSE_WaitForNextDoesNotLeakGoroutines(t *testing.T) {
	sub := newStubSubscriber()
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{
			"kits": {{Name: "s1"}},
		},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.subscriber = sub
	hub.safetyInterval = 5 * time.Second // safety timer never wins.

	client := &sseClient{ch: make(chan hubEvent, 64), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() {
		hub.removeClient(client)
		// Allow the poll loop to observe zero clients and exit before
		// we record the post-test goroutine count.
		time.Sleep(50 * time.Millisecond)
	})

	// Drain bootstrap.
	select {
	case <-client.ch:
	case <-time.After(time.Second):
		t.Fatal("no bootstrap")
	}

	// Let the loop settle into waitForNext.
	time.Sleep(50 * time.Millisecond)
	baseline := runtime.NumGoroutine()

	// Fire many bumps in a row. Each one wakes waitForNext, runs the
	// loop body, and re-enters waitForNext. With the old goroutine leak
	// each iteration would orphan one timer-reader goroutine.
	const iterations = 200
	for i := 0; i < iterations; i++ {
		// Drain pending events so the SSE client channel doesn't fill.
		for len(client.ch) > 0 {
			<-client.ch
		}
		sub.Bump("kits")
		time.Sleep(2 * time.Millisecond)
	}

	// Give the loop a moment to settle back into waitForNext after the
	// last bump, and drain any trailing events.
	time.Sleep(100 * time.Millisecond)
	for len(client.ch) > 0 {
		<-client.ch
	}
	time.Sleep(50 * time.Millisecond)

	after := runtime.NumGoroutine()
	// Allow a small slack — runtime + test framework can fluctuate. A
	// real leak would show ~200 extra goroutines, so a threshold of 20
	// is generous but well below the leak signal.
	if after-baseline > 20 {
		t.Errorf("goroutine count grew by %d after %d bumps (baseline %d, after %d) — possible leak in waitForNext",
			after-baseline, iterations, baseline, after)
	}
}

// coverageSubscriber is a WindowChangeSubscriber whose Covers result is driven
// by a per-server map. Generation/Wait are inert (never fire) — this stub
// exists only to exercise safetyIntervalEffective's coverage branching.
type coverageSubscriber struct{ covered map[string]bool }

func (coverageSubscriber) Generation(string) int64            { return 0 }
func (coverageSubscriber) Wait(string, int64) <-chan struct{} { return make(chan struct{}) }
func (c coverageSubscriber) Covers(server string) bool        { return c.covered[server] }

// TestSafetyIntervalEffective verifies the per-server interval selection that
// fixes the SSE-sync latency: the long control-mode interval applies only when
// EVERY watched server is covered; one uncovered server (e.g. an rk-test-*
// server the supervisor skips) forces the fast cadence so its external changes
// surface within the test timeout instead of waiting for the 12s backstop.
func TestSafetyIntervalEffective(t *testing.T) {
	t.Run("no subscriber -> legacy fast", func(t *testing.T) {
		h := newSSEHub(&fetchTracker{}, nil, nil, nil)
		if got := h.safetyIntervalEffective([]string{"any"}, nil); got != legacyPollInterval {
			t.Fatalf("got %v, want %v", got, legacyPollInterval)
		}
	})
	t.Run("all covered -> long safety interval", func(t *testing.T) {
		h := newSSEHub(&fetchTracker{}, nil, nil, nil)
		sub := coverageSubscriber{covered: map[string]bool{"a": true, "b": true}}
		if got := h.safetyIntervalEffective([]string{"a", "b"}, sub); got != safetyPollInterval {
			t.Fatalf("got %v, want %v", got, safetyPollInterval)
		}
	})
	t.Run("any uncovered -> legacy fast", func(t *testing.T) {
		h := newSSEHub(&fetchTracker{}, nil, nil, nil)
		sub := coverageSubscriber{covered: map[string]bool{"a": true, "rk-test-e2e": false}}
		if got := h.safetyIntervalEffective([]string{"a", "rk-test-e2e"}, sub); got != legacyPollInterval {
			t.Fatalf("got %v, want %v (an uncovered server must force the fast cadence)", got, legacyPollInterval)
		}
	})
	t.Run("explicit override wins", func(t *testing.T) {
		h := newSSEHub(&fetchTracker{}, nil, nil, nil)
		h.safetyInterval = 99 * time.Millisecond
		if got := h.safetyIntervalEffective([]string{"uncovered"}, coverageSubscriber{covered: map[string]bool{}}); got != 99*time.Millisecond {
			t.Fatalf("got %v, want explicit override 99ms", got)
		}
	})
	t.Run("metrics-only sentinel is excluded from coverage gate", func(t *testing.T) {
		// The always-open metrics-only sentinel can never be Covers()-ed (no
		// control-mode Client for a non-server key). It must NOT drag the whole
		// slice down to the fast legacy cadence: a co-attached covered real
		// server keeps the long safety interval. This is the cost-regression
		// fix — without the sentinel exclusion, one metrics-only client (held
		// open by the Host home ~always) would 5x FetchSessions calls.
		h := newSSEHub(&fetchTracker{}, nil, nil, nil)
		sub := coverageSubscriber{covered: map[string]bool{"real": true}}
		if got := h.safetyIntervalEffective([]string{"real", metricsOnlyServer}, sub); got != safetyPollInterval {
			t.Fatalf("got %v, want %v (the metrics-only sentinel must not force the fast cadence)", got, safetyPollInterval)
		}
	})
	t.Run("metrics-only sentinel alone -> legacy fast", func(t *testing.T) {
		// The bare `/` Host home holds ONLY the metrics-only sentinel (zero
		// attached servers). The sentinel is never Covers()-ed and its Wait
		// channel never fires, so falling through to the 12s safety backstop
		// would make host health on `/` update ~12s apart instead of the
		// intended ~2.5s tick. A sentinel-only slice does no session-fetching,
		// so the fast legacy cadence is correct and free.
		h := newSSEHub(&fetchTracker{}, nil, nil, nil)
		if got := h.safetyIntervalEffective([]string{metricsOnlyServer}, coverageSubscriber{covered: map[string]bool{}}); got != legacyPollInterval {
			t.Fatalf("got %v, want %v (a sentinel-only slice must tick fast so `/` host metrics stay ~2.5s fresh)", got, legacyPollInterval)
		}
	})
}

// drainBootstrap drains the initial bootstrap snapshot (and any trailing
// bootstrap events) from a freshly-added client so a subsequent assertion sees
// only post-mutation events. Mirrors the drain sequence in the existing tests.
func drainBootstrap(t *testing.T, ch <-chan hubEvent) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("no bootstrap snapshot delivered")
	}
	drainDeadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(drainDeadline) {
		select {
		case <-ch:
		default:
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// TestSSE_WakeTriggersRebuildBeforeSafetyInterval verifies the core wake seam:
// a wake() on a server makes the loop snapshot+broadcast well before the
// safety-net cadence would — the fix for the 5–10s color-apply latency.
func TestSSE_WakeTriggersRebuildBeforeSafetyInterval(t *testing.T) {
	sub := newStubSubscriber()
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{
			"kits": {{Name: "s1", Windows: []tmux.WindowInfo{{Index: 0, Name: "w0", IsActiveWindow: true}}}},
		},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.subscriber = sub
	hub.safetyInterval = 5 * time.Second // long enough that the timer clearly can't drive this.

	client := &sseClient{ch: make(chan hubEvent, 8), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })
	drainBootstrap(t, client.ch)

	// Change the result and wake — the loop must observe it via the wake case
	// (no subscriber Bump), invalidating the fetch cache.
	tracker.mu.Lock()
	tracker.result["kits"] = []sessions.ProjectSession{{
		Name:    "s1",
		Windows: []tmux.WindowInfo{{Index: 0, Name: "w0", IsActiveWindow: false}, {Index: 1, Name: "w1", IsActiveWindow: true}},
	}}
	tracker.mu.Unlock()

	time.Sleep(50 * time.Millisecond) // let the loop settle into waitForNext
	wakeTime := time.Now()
	hub.wake("kits")

	deadline := time.After(2 * time.Second)
	for {
		select {
		case b := <-client.ch:
			got := b.String()
			if strings.Contains(got, "event: sessions") && strings.Contains(got, "\"w1\"") {
				if elapsed := time.Since(wakeTime); elapsed > 1*time.Second {
					t.Errorf("wake-driven snapshot took %v (want sub-second)", elapsed)
				}
				return
			}
		case <-deadline:
			t.Fatalf("never observed wake-driven snapshot containing w1 (fetches: %d)", tracker.count.Load())
		}
	}
}

// TestSSE_WakeWorksWithNilSubscriber verifies wake drives the loop even when
// subscriber == nil (unit-test hubs, PTY-unavailable hosts) — where the loop
// previously short-circuited to a timer-only wait. Uses a long safety interval
// so a passing test must be driven by the wake, not the timer.
func TestSSE_WakeWorksWithNilSubscriber(t *testing.T) {
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{"kits": {{Name: "s1"}}},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	// subscriber left nil.
	hub.safetyInterval = 5 * time.Second

	client := &sseClient{ch: make(chan hubEvent, 8), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })
	drainBootstrap(t, client.ch)

	tracker.mu.Lock()
	tracker.result["kits"] = []sessions.ProjectSession{{Name: "s1"}, {Name: "s2"}}
	tracker.mu.Unlock()

	time.Sleep(50 * time.Millisecond)
	wakeTime := time.Now()
	hub.wake("kits")

	deadline := time.After(2 * time.Second)
	for {
		select {
		case b := <-client.ch:
			if strings.Contains(b.String(), "s2") {
				if elapsed := time.Since(wakeTime); elapsed > 1*time.Second {
					t.Errorf("wake-driven snapshot (nil subscriber) took %v (want sub-second)", elapsed)
				}
				return
			}
		case <-deadline:
			t.Fatalf("never observed wake-driven snapshot containing s2 with nil subscriber")
		}
	}
}

// TestSSE_WakeUnknownServerIsNoOp verifies that waking a server with no
// connected clients / an unknown name is a harmless no-op (no panic, no effect
// on the polled server). It must not disturb the running loop.
func TestSSE_WakeUnknownServerIsNoOp(t *testing.T) {
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{"kits": {{Name: "s1"}}},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.safetyInterval = 200 * time.Millisecond

	client := &sseClient{ch: make(chan hubEvent, 16), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })
	drainBootstrap(t, client.ch)

	// Waking servers that are not in the poll set must not panic and must not
	// wedge the loop. Also exercise waking BEFORE any poll observes the channel.
	hub.wake("nonexistent")
	hub.wake("also-not-here")
	hub.wake("nonexistent") // coalesce on an unpolled server

	// The loop stays healthy: a real mutation on the polled server still lands
	// (here via the fast safety cadence, since we don't wake "kits").
	tracker.mu.Lock()
	tracker.result["kits"] = []sessions.ProjectSession{{Name: "s1"}, {Name: "s2"}}
	tracker.mu.Unlock()

	deadline := time.After(1 * time.Second)
	for {
		select {
		case b := <-client.ch:
			if strings.Contains(b.String(), "s2") {
				return
			}
		case <-deadline:
			t.Fatal("polled server stopped updating after waking unknown servers")
		}
	}
}

// TestSSE_WakeDoesNotBusyLoop verifies coalescing / at-least-once: after a wake
// is served, the loop settles back into waitForNext instead of spinning on
// FetchSessions. With a long safety interval, a correct loop fetches only a
// bounded number of times after the wake is consumed.
func TestSSE_WakeDoesNotBusyLoop(t *testing.T) {
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{"kits": {{Name: "s1"}}},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.safetyInterval = 5 * time.Second // timer must not drive fetches during the window.

	client := &sseClient{ch: make(chan hubEvent, 64), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })
	drainBootstrap(t, client.ch)

	// Fire a burst of wakes, then measure fetches over a window that is well
	// short of the 5s safety interval. Each wake is entitled to at most one
	// extra pass (at-least-once); a busy-loop would fetch continuously because
	// the wake channel was never retired.
	time.Sleep(50 * time.Millisecond)
	for i := 0; i < 5; i++ {
		hub.wake("kits")
	}
	// Let the burst be served and the loop settle back into waitForNext.
	time.Sleep(150 * time.Millisecond)
	start := tracker.count.Load()
	// Drain any events so the client channel can't fill and stall the loop.
	for len(client.ch) > 0 {
		<-client.ch
	}
	time.Sleep(300 * time.Millisecond)
	got := tracker.count.Load() - start
	if got > 5 {
		t.Errorf("FetchSessions called %d times in 300ms after the wake burst was served — looks like a busy-loop", got)
	}
}

// TestSSE_WakeInvalidatesFetchCache verifies that a woken pass observes the
// post-mutation tmux state even when a <500ms-old snapshot is cached: the
// consumed wake marks the server event-driven, which invalidates the sseCacheTTL
// cache in poll(). Without the invalidation the woken pass would serve the
// pre-mutation cached fetch and the fix would silently degrade to the safety tick.
func TestSSE_WakeInvalidatesFetchCache(t *testing.T) {
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{"kits": {{Name: "s1"}}},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.safetyInterval = 5 * time.Second

	client := &sseClient{ch: make(chan hubEvent, 32), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })
	drainBootstrap(t, client.ch)

	// Prime a fresh cache entry via a first wake pass (still "s1"), so the next
	// wake lands within the 500ms TTL and would hit a cached pre-mutation fetch
	// if the cache were NOT invalidated.
	time.Sleep(50 * time.Millisecond)
	hub.wake("kits")
	time.Sleep(100 * time.Millisecond) // pass runs; cache is now < 500ms old
	for len(client.ch) > 0 {
		<-client.ch
	}

	// Mutate, then wake again — all within the 500ms TTL of the primed cache.
	tracker.mu.Lock()
	tracker.result["kits"] = []sessions.ProjectSession{{Name: "s1"}, {Name: "s2"}}
	tracker.mu.Unlock()
	hub.wake("kits")

	deadline := time.After(2 * time.Second)
	for {
		select {
		case b := <-client.ch:
			if strings.Contains(b.String(), "s2") {
				return // post-mutation state surfaced → cache was invalidated
			}
		case <-deadline:
			t.Fatal("woken pass served a stale cached fetch — eventDrivenServers cache invalidation missing")
		}
	}
}

// Silence unused-import warning if the kit changes shape.
var _ = fmt.Sprintf

// TestSSE_DebounceCoalescesBumpBurst: a burst of subscriber generation bumps
// inside one sseEventDebounce window costs ONE derive (FetchSessions call),
// not one per bump — the event-driven derive rate is floored at the window.
// A bump arriving after the window closes derives again (nothing lost).
func TestSSE_DebounceCoalescesBumpBurst(t *testing.T) {
	sub := newStubSubscriber()
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{
			"kits": {{Name: "s1"}},
		},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.subscriber = sub
	hub.safetyInterval = 30 * time.Second // timer never wins in this test

	client := &sseClient{ch: make(chan hubEvent, 64), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })

	// Drain bootstrap and let the loop park in waitForNext.
	select {
	case <-client.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("no bootstrap snapshot delivered")
	}
	time.Sleep(150 * time.Millisecond)
	for len(client.ch) > 0 {
		<-client.ch
	}

	start := tracker.count.Load()

	// Five bumps well inside one 300ms window.
	for i := 0; i < 5; i++ {
		sub.Bump("kits")
		time.Sleep(30 * time.Millisecond)
	}
	// Wait out the window plus the pass itself.
	time.Sleep(800 * time.Millisecond)

	if got := tracker.count.Load() - start; got != 1 {
		t.Errorf("burst of 5 bumps drove %d derives, want 1 (coalesced)", got)
	}

	// A bump after the window derives again.
	sub.Bump("kits")
	time.Sleep(800 * time.Millisecond)
	if got := tracker.count.Load() - start; got != 2 {
		t.Errorf("post-window bump: total derives = %d, want 2", got)
	}
}

// TestSSE_WakeBypassesPendingDebounce: an explicit wake() landing while a
// subscriber-bump debounce window is pending ends the wait immediately — the
// wake seam's sub-second post-mutation repaint must not be delayed by the
// coalescing. The window is set LONG (2s) so a pass arriving promptly after
// the wake can only mean the bypass worked.
func TestSSE_WakeBypassesPendingDebounce(t *testing.T) {
	sub := newStubSubscriber()
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{
			"kits": {{Name: "s1", Windows: []tmux.WindowInfo{{Index: 0, Name: "w0", IsActiveWindow: true}}}},
		},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.subscriber = sub
	hub.safetyInterval = 30 * time.Second
	hub.eventDebounce = 2 * time.Second

	client := &sseClient{ch: make(chan hubEvent, 64), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })

	select {
	case <-client.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("no bootstrap snapshot delivered")
	}
	time.Sleep(150 * time.Millisecond)
	for len(client.ch) > 0 {
		<-client.ch
	}

	// New content so the post-wake snapshot is recognizable.
	tracker.mu.Lock()
	tracker.result["kits"] = []sessions.ProjectSession{{
		Name:    "s1",
		Windows: []tmux.WindowInfo{{Index: 1, Name: "w1", IsActiveWindow: true}},
	}}
	tracker.mu.Unlock()

	// Open the debounce window with a bump, then wake mid-window.
	sub.Bump("kits")
	time.Sleep(100 * time.Millisecond)
	wakeTime := time.Now()
	hub.wake("kits")

	deadline := time.After(3 * time.Second)
	for {
		select {
		case b := <-client.ch:
			if strings.Contains(b.String(), "\"w1\"") {
				if elapsed := time.Since(wakeTime); elapsed > time.Second {
					t.Errorf("wake during pending debounce took %v (want well under the 2s window)", elapsed)
				}
				return
			}
		case <-deadline:
			t.Fatal("never observed the wake-driven snapshot containing w1")
		}
	}
}

// flakyFetcher fails FetchSessions for servers in its fail set with a
// TRANSIENT (non-server-gone) error — the poll loop logs and keeps the server
// in the poll set, so no snapshot is ever cached until the flag clears.
type flakyFetcher struct {
	mu     sync.Mutex
	fail   map[string]bool
	result map[string][]sessions.ProjectSession
	count  atomic.Int64
}

func (f *flakyFetcher) FetchSessions(_ context.Context, server string) ([]sessions.ProjectSession, error) {
	f.count.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail[server] {
		return nil, fmt.Errorf("transient fetch failure for %s", server)
	}
	return f.result[server], nil
}

func (f *flakyFetcher) clearFail(server string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.fail, server)
}

// TestSSE_ColdSubscribeNewServerUnparksLoop covers the cold-subscribe shape
// where the server is NEW to the poll set entirely: the loop parked in
// waitForNext built its wait cases from the previous server list, so no
// per-server signal can reach it — only the membership wake fired by addClient
// unparks it. With the long safety interval in effect, the new server's first
// snapshot must still arrive promptly.
func TestSSE_ColdSubscribeNewServerUnparksLoop(t *testing.T) {
	sub := newStubSubscriber()
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{
			"kits":  {{Name: "s1"}},
			"other": {{Name: "o1"}},
		},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.setSubscriber(sub)
	hub.safetyInterval = 30 * time.Second // parked: the timer can never drive this test

	clientKits := &sseClient{ch: make(chan hubEvent, 16), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(clientKits)
	t.Cleanup(func() { hub.removeClient(clientKits) })
	drainBootstrap(t, clientKits.ch)

	// Let the loop settle into waitForNext on ["kits"].
	time.Sleep(100 * time.Millisecond)

	// A client subscribes to a server NOT in the parked wait's case list.
	subscribeAt := time.Now()
	clientOther := &sseClient{ch: make(chan hubEvent, 16), server: "other"}
	hub.addClient(clientOther)
	t.Cleanup(func() { hub.removeClient(clientOther) })

	deadline := time.After(3 * time.Second)
	for {
		select {
		case b := <-clientOther.ch:
			if got := b.String(); strings.Contains(got, "event: sessions") && strings.Contains(got, "o1") {
				if elapsed := time.Since(subscribeAt); elapsed > 2*time.Second {
					t.Errorf("new-server first snapshot took %v (want well under the 30s safety interval)", elapsed)
				}
				return
			}
		case <-deadline:
			t.Fatal("never observed a first snapshot for the newly subscribed server — the parked loop was not woken")
		}
	}
}

// TestSSE_ColdSubscribeInSetServerWakes covers the second cold shape: the server
// IS in the poll set but has no cached snapshot (its first fetch failed), so the
// subscribe ack carries null and the ack path wakes the loop for that server —
// the next pass fetches it promptly instead of waiting out the safety interval.
func TestSSE_ColdSubscribeInSetServerWakes(t *testing.T) {
	fetcher := &flakyFetcher{
		fail:   map[string]bool{"flaky": true},
		result: map[string][]sessions.ProjectSession{"flaky": {{Name: "f1"}}},
	}
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.setSubscriber(newStubSubscriber())
	hub.safetyInterval = 30 * time.Second

	// First subscriber: the fetch fails, so no previousJSON is ever cached and
	// the loop parks on the long safety interval.
	sc1 := newTestStateConn(hub, "c1", 16)
	startTestPoll(t, hub)
	hub.stateSubscribe(sc1, clientMsg{Op: opSubscribe, Kind: kindServer, Key: "flaky", Req: 1})
	t.Cleanup(func() { hub.dropStateConn(sc1) })
	time.Sleep(100 * time.Millisecond) // failed first pass done; loop parked

	// The fetch recovers, then a second connection subscribes to the same
	// (in-set, snapshot-less) server.
	fetcher.clearFail("flaky")
	subscribeAt := time.Now()
	sc2 := newTestStateConn(hub, "c2", 16)
	hub.stateSubscribe(sc2, clientMsg{Op: opSubscribe, Kind: kindServer, Key: "flaky", Req: 1})
	t.Cleanup(func() { hub.dropStateConn(sc2) })

	// The ack must carry a null snapshot (this IS the cold case), then the
	// woken pass must deliver the first sessions snapshot promptly.
	sawNullAck := false
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-sc2.ch:
			m := map[string]json.RawMessage{}
			if json.Unmarshal(ev.renderEnvelope(), &m) != nil {
				continue
			}
			switch rawStr(m, "op") {
			case "ack":
				if string(m["snapshot"]) != "null" {
					t.Fatalf("cold subscribe ack carried a non-null snapshot: %s", m["snapshot"])
				}
				sawNullAck = true
			case "event":
				if rawStr(m, "type") == "sessions" && strings.Contains(string(m["data"]), "f1") {
					if !sawNullAck {
						t.Fatal("sessions snapshot arrived before the cold ack")
					}
					if elapsed := time.Since(subscribeAt); elapsed > 2*time.Second {
						t.Errorf("cold in-set subscribe snapshot took %v (want well under the 30s safety interval)", elapsed)
					}
					return
				}
			}
		case <-deadline:
			t.Fatal("never observed the wake-driven first snapshot for the in-set cold server")
		}
	}
}

// TestSSE_WarmResubscribeDoesNotWake is the storm guard: a subscribe that finds
// a cached snapshot (warm) fires NO wake, and a key already in h.clients fires
// NO membership wake — so a warm resubscribe must not cost an extra fetch pass
// while the loop is parked on the long safety interval.
func TestSSE_WarmResubscribeDoesNotWake(t *testing.T) {
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{"kits": {{Name: "s1"}}},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.safetyInterval = 30 * time.Second

	sc1 := newTestStateConn(hub, "w1", 16)
	startTestPoll(t, hub)
	hub.stateSubscribe(sc1, clientMsg{Op: opSubscribe, Kind: kindServer, Key: "kits", Req: 1})
	t.Cleanup(func() { hub.dropStateConn(sc1) })
	drainBootstrap(t, sc1.ch)

	// Wait out the 500ms fetch-cache TTL so any wrongly-woken pass WOULD
	// re-fetch (a fresh cache hit would mask a spurious wake).
	time.Sleep(600 * time.Millisecond)
	start := tracker.count.Load()

	sc2 := newTestStateConn(hub, "w2", 16)
	hub.stateSubscribe(sc2, clientMsg{Op: opSubscribe, Kind: kindServer, Key: "kits", Req: 1})
	t.Cleanup(func() { hub.dropStateConn(sc2) })

	// The warm ack carries the cached snapshot.
	sawWarmAck := false
	deadline := time.After(time.Second)
	for !sawWarmAck {
		select {
		case ev := <-sc2.ch:
			m := map[string]json.RawMessage{}
			if json.Unmarshal(ev.renderEnvelope(), &m) != nil {
				continue
			}
			if rawStr(m, "op") == "ack" {
				if string(m["snapshot"]) == "null" {
					t.Fatal("warm resubscribe ack carried a null snapshot")
				}
				sawWarmAck = true
			}
		case <-deadline:
			t.Fatal("no ack for the warm resubscribe")
		}
	}

	// Parked on the 30s safety interval with no wake: no fetch may happen.
	time.Sleep(400 * time.Millisecond)
	if got := tracker.count.Load(); got != start {
		t.Errorf("warm resubscribe drove %d extra fetches (want 0 — no wake may fire)", got-start)
	}
	if hub.consumeMembershipWake() {
		t.Error("membership wake fired for an already-registered key")
	}
}

// TestSSE_ResubscribeReapedKeyRecoversFreshness covers the unsubscribe →
// resubscribe path: removeClientLocked deletes the emptied key from h.clients,
// so a later subscribe of the same server counts as NEW and re-fires the
// membership wake — freshness recovers promptly even though the loop is parked
// on the long safety interval.
func TestSSE_ResubscribeReapedKeyRecoversFreshness(t *testing.T) {
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{"kits": {{Name: "s1"}}},
	}
	hub := newSSEHub(tracker, nil, nil, nil)
	hub.safetyInterval = 30 * time.Second

	c1 := &sseClient{ch: make(chan hubEvent, 16), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(c1)
	drainBootstrap(t, c1.ch)

	// Unsubscribe the last client: the key leaves h.clients while the loop
	// stays parked (it only observes the empty set on its next pass).
	hub.removeClient(c1)

	// Wait out the fetch-cache TTL so the recovery pass demonstrably refetches.
	time.Sleep(600 * time.Millisecond)
	start := tracker.count.Load()

	c2 := &sseClient{ch: make(chan hubEvent, 16), server: "kits"}
	hub.addClient(c2)
	t.Cleanup(func() { hub.removeClient(c2) })

	deadline := time.After(2 * time.Second)
	for tracker.count.Load() == start {
		select {
		case <-deadline:
			t.Fatal("resubscribe of a reaped key did not unpark the loop — no refetch observed")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
}
