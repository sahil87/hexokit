package api

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"hexokit/internal/prstatus"
	"hexokit/internal/sessions"
	"hexokit/internal/tmux"
)

// midFlightFetcher scripts FetchSessions per call: call 1 returns baseline
// (the bootstrap snapshot), call 2 signals `entered` and blocks on `release`
// before returning baseline (the in-flight unit), and every later call returns
// changed data. It lets a test hold a poll unit in flight deterministically
// while a subscriber bump lands.
type midFlightFetcher struct {
	mu       sync.Mutex
	calls    int
	entered  chan struct{}
	release  chan struct{}
	baseline []sessions.ProjectSession
	changed  []sessions.ProjectSession
}

func (f *midFlightFetcher) FetchSessions(ctx context.Context, server string) ([]sessions.ProjectSession, error) {
	f.mu.Lock()
	f.calls++
	call := f.calls
	f.mu.Unlock()
	switch call {
	case 1:
		return f.baseline, nil
	case 2:
		close(f.entered)
		<-f.release
		return f.baseline, nil
	default:
		return f.changed, nil
	}
}

// TestSSE_PendingEventDrivenDispatchSurvivesResultsOnlyTick is the lost-wakeup
// regression test: a generation bump consumed while the server's poll unit is
// in flight is skipped at dispatch (single-flight) and its eventDrivenServers
// flag retained — the completion's results wake must then yield a FULL tick
// that dispatches the retained flag, so the fresh snapshot broadcasts promptly
// after the unit completes. On the pre-fix code (resultsOnly ignoring pending
// flags) the retained flag waits out the safety timer and this test times out.
func TestSSE_PendingEventDrivenDispatchSurvivesResultsOnlyTick(t *testing.T) {
	fetcher := &midFlightFetcher{
		entered:  make(chan struct{}),
		release:  make(chan struct{}),
		baseline: []sessions.ProjectSession{{Name: "s1"}},
		changed:  []sessions.ProjectSession{{Name: "s1"}, {Name: "s2"}},
	}
	sub := newStubSubscriber()
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.subscriber = sub
	// Long enough that a broadcast deferred to the safety timer clearly fails
	// the prompt-delivery deadline below.
	hub.safetyInterval = 10 * time.Second

	client := &sseClient{ch: make(chan hubEvent, 64), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })

	// Bootstrap snapshot (fetch call 1).
	select {
	case <-client.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("no bootstrap snapshot delivered")
	}
	// Drain any bootstrap stragglers (board bootstrap etc.) while the loop parks.
	drainDeadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(drainDeadline) {
		select {
		case <-client.ch:
		default:
			time.Sleep(20 * time.Millisecond)
		}
	}

	// Bump 1 dispatches the unit that blocks in FetchSessions (call 2).
	sub.Bump("kits")
	select {
	case <-fetcher.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("poll unit never entered the blocking fetch")
	}

	// Bump 2 lands while the unit is in flight: the loop consumes it, marks the
	// server event-driven, and the dispatch pass skips it (single-flight). The
	// sleep lets the parked loop run that tick before the unit is released.
	sub.Bump("kits")
	time.Sleep(300 * time.Millisecond)

	// Unit completes (returns baseline — deduped against the bootstrap payload,
	// so only a post-completion re-dispatch can deliver the changed data).
	close(fetcher.release)

	// The results wake must trigger a full tick that dispatches the retained
	// flag: fetch call 3 returns the changed data. Far below the 10s safety
	// interval — a deferred-to-safety-timer broadcast fails here.
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-client.ch:
			if ev.typ == "sessions" && strings.Contains(ev.String(), "s2") {
				return
			}
		case <-deadline:
			t.Fatal("changed snapshot not delivered promptly after unit completion — pending event-driven dispatch was lost to a results-only tick")
		}
	}
}

// TestSSE_RacePollVsHandlerCacheAccess is the race-detector regression test for
// the sseHub cache synchronization: the poll goroutine's h.cache map operations
// (event-driven invalidate, TTL read, post-fetch write) and the attachPRStatus
// in-place mutation of the cached session slice run concurrently with
// handler-side readers of the same map and slice (setPreviewScope →
// sendCachedPreviewLocked, under h.mu). Under `go test -race` this fails on the
// pre-fix code (poll-side accesses were unsynchronized) and passes once every
// h.cache access is under h.mu.
func TestSSE_RacePollVsHandlerCacheAccess(t *testing.T) {
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{
			"kits": {{
				Name: "s1",
				Windows: []tmux.WindowInfo{
					{Index: 0, Name: "w0", WindowID: "@1", IsActiveWindow: true, PrURL: strp("u1")},
				},
			}},
		},
	}
	hub := newSSEHub(tracker, nil, nil, stubSnapshotter{snap: map[string]prstatus.PRStatus{
		"u1": {Number: 1, URL: "u1", State: "open", Checks: "pass"},
	}})
	// Fast ticks so cache writes (TTL expiry) and cache-hit attachPRStatus
	// re-runs interleave densely with the handler traffic below.
	hub.safetyInterval = 20 * time.Millisecond
	// No real tmux execs: the expanded-session union would otherwise drive
	// capturePreviewForWindow subprocesses for a nonexistent server. The stub
	// returns text so previousPreviewJSON is non-empty — sendCachedPreviewLocked
	// returns early on an empty preview cache and would never reach the h.cache
	// read this test exists to race.
	hub.captureFn = func(tmux.WindowInfo, string) (string, bool) { return "preview", true }

	client := &sseClient{ch: make(chan hubEvent, 512), server: "kits", connID: "c1", expanded: map[string]bool{"s1": true}}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })

	stop := make(chan struct{})
	var wg sync.WaitGroup

	// Handler-side traffic: preview-scope declarations re-read h.cache and the
	// cached session slice under h.mu.
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					hub.setPreviewScope("kits", "c1", []string{"s1"})
				}
			}
		}()
	}

	// Wake traffic: each consumed wake marks the server event-driven, forcing
	// the next pass's cache invalidate + re-fetch + write-back.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				hub.wake("kits")
			}
		}
	}()

	// Drain so the client channel never fills (a full channel would wedge the
	// loop and shrink the interleaving window).
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			case <-client.ch:
			}
		}
	}()

	time.Sleep(800 * time.Millisecond)
	close(stop)
	wg.Wait()
}

// TestSSE_RaceSetWindowChangeSubscriberVsPollLoop is the race-detector
// regression test for the subscriber field guard: wiring (and re-wiring) the
// WindowChangeSubscriber from another goroutine while the poll loop runs must
// not race the loop's per-wait subscriber reads, and the loop must pick the
// subscriber up on a subsequent iteration. Under `go test -race` this fails on
// the pre-fix code (a plain field write racing plain poll-path reads).
func TestSSE_RaceSetWindowChangeSubscriberVsPollLoop(t *testing.T) {
	tracker := &fetchTracker{
		result: map[string][]sessions.ProjectSession{
			"kits": {{Name: "s1"}},
		},
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	server := &Server{logger: logger, sessions: tracker, hostname: "test"}
	server.initSSEHub()
	hub := server.sseHub
	hub.safetyInterval = 20 * time.Millisecond

	client := &sseClient{ch: make(chan hubEvent, 256), server: "kits"}
	startTestPoll(t, hub)
	hub.addClient(client)
	t.Cleanup(func() { hub.removeClient(client) })

	stop := make(chan struct{})
	var wg sync.WaitGroup

	// The serve-time seam, racing the running loop (an early client connect
	// materialises and starts the hub before rk serve wires the Supervisor).
	sub := newStubSubscriber()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				server.SetWindowChangeSubscriber(sub)
				server.SetWindowChangeSubscriber(nil)
			}
		}
	}()

	// Drain so the client channel never fills.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			case <-client.ch:
			}
		}
	}()

	time.Sleep(500 * time.Millisecond)
	close(stop)
	wg.Wait()

	// Final wiring: the loop picks the subscriber up on a subsequent iteration
	// and stays healthy (fetches keep flowing).
	server.SetWindowChangeSubscriber(sub)
	tracker.mu.Lock()
	tracker.result["kits"] = []sessions.ProjectSession{{Name: "s1"}, {Name: "s2"}}
	tracker.mu.Unlock()
	sub.Bump("kits")

	deadline := time.After(2 * time.Second)
	for {
		select {
		case b := <-client.ch:
			if got := b.String(); b.typ == "sessions" && strings.Contains(got, "s2") {
				return
			}
		case <-deadline:
			t.Fatal("loop did not deliver a snapshot after SetWindowChangeSubscriber + bump")
		}
	}
}

// pruneScenarioFetcher scripts FetchSessions per server for the stale-flag
// prune test: the second "kits" call signals `entered` and blocks on `release`
// (the in-flight unit); every other call returns immediately. Per-server call
// counts let the test observe dispatch cadence for the surviving server.
type pruneScenarioFetcher struct {
	mu      sync.Mutex
	counts  map[string]int
	entered chan struct{}
	release chan struct{}
}

func (f *pruneScenarioFetcher) FetchSessions(ctx context.Context, server string) ([]sessions.ProjectSession, error) {
	f.mu.Lock()
	f.counts[server]++
	call := f.counts[server]
	f.mu.Unlock()
	if server == "kits" && call == 2 {
		close(f.entered)
		<-f.release
	}
	return []sessions.ProjectSession{{Name: server + "-s1"}}, nil
}

func (f *pruneScenarioFetcher) countFor(server string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[server]
}

// TestSSE_StalePendingFlagPrunedWhenServerLeavesPollSet guards the tick-top
// prune of eventDrivenServers: a flag set for a server whose unit is in flight
// is undispatchable once that server's last client disconnects (the key leaves
// h.clients), and — because pending flags make completion ticks full ticks —
// a stale entry would otherwise turn every results wake into a dispatching
// tick, self-perpetuating (dispatch → complete → results wake → dispatch …)
// against the surviving servers until the loop exits. With the prune, the
// completion after the disconnect folds quietly: the surviving server sees no
// runaway re-dispatch ahead of the (deliberately long) safety timer.
func TestSSE_StalePendingFlagPrunedWhenServerLeavesPollSet(t *testing.T) {
	fetcher := &pruneScenarioFetcher{
		counts:  map[string]int{},
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	sub := newStubSubscriber()
	hub := newSSEHub(fetcher, nil, nil, nil)
	hub.subscriber = sub
	hub.safetyInterval = 10 * time.Second

	// Keep "other" subscribed to detect unintended polling of a surviving
	// server after "kits" loses its last client.
	kitsClient := &sseClient{ch: make(chan hubEvent, 64), server: "kits"}
	otherClient := &sseClient{ch: make(chan hubEvent, 64), server: "other"}
	startTestPoll(t, hub)
	hub.addClient(kitsClient)
	hub.addClient(otherClient)
	t.Cleanup(func() { hub.removeClient(otherClient) })

	// Drain both clients continuously; the test asserts on fetch counts, not
	// payloads, so nothing is lost by discarding events.
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for _, c := range []*sseClient{kitsClient, otherClient} {
		wg.Add(1)
		go func(ch chan hubEvent) {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				case <-ch:
				}
			}
		}(c.ch)
	}
	t.Cleanup(func() { close(stop); wg.Wait() })

	// Let the bootstrap fetches land, then hold the next "kits" unit in flight.
	deadline := time.After(2 * time.Second)
	for fetcher.countFor("kits") < 1 {
		select {
		case <-deadline:
			t.Fatal("no bootstrap fetch for kits")
		case <-time.After(20 * time.Millisecond):
		}
	}
	sub.Bump("kits")
	select {
	case <-fetcher.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("kits unit never entered the blocking fetch")
	}

	// A second bump lands mid-flight (dispatch skipped, flag retained), then
	// the last "kits" client disconnects — the key leaves the poll set, so the
	// retained flag can never be consumed by a dispatch.
	sub.Bump("kits")
	time.Sleep(300 * time.Millisecond)
	hub.removeClient(kitsClient)
	time.Sleep(100 * time.Millisecond)

	baseline := fetcher.countFor("other")
	close(fetcher.release)

	// Without the prune, the completion tick dispatches "other", whose own
	// completion re-arms another full tick (the stale flag never clears): the
	// loop spins in full ticks, re-fetching "other" on every 500ms cache
	// expiry (~4 fetches in this window; the spin itself is faster but
	// cache-gated). With the prune, the completion tick folds quietly and the
	// loop parks until the safety timer — no re-fetch at all in this window.
	time.Sleep(2 * time.Second)
	grown := fetcher.countFor("other") - baseline
	if grown > 1 {
		t.Fatalf("runaway re-dispatch after stale-flag scenario: %d fetches of surviving server in 2s (want <= 1) — pending-flag prune regressed", grown)
	}
}
