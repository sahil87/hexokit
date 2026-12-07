package gigfacts

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// stubLocator is a ChatLocator wired to a counting chatPath stub and a
// controllable clock, over facts built from rows.
type stubLocator struct {
	*ChatLocator
	mu        sync.Mutex
	calls     int
	current   Facts
	clock     time.Time
	release   chan struct{} // when non-nil, every chatPath call blocks until closed
	blocked   chan struct{} // signals a call entered the stub
	completed chan struct{} // signals a call finished (flight-limit sequencing)
	answer    func(ref string) (ChatLocation, error)
}

func newStubLocator(t *testing.T, facts Facts) *stubLocator {
	t.Helper()
	s := &stubLocator{clock: time.Unix(1_700_000_000, 0), current: facts}
	s.ChatLocator = NewChatLocator(func() Facts {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.current
	})
	l := s.ChatLocator
	l.now = func() time.Time {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.clock
	}
	l.chatPath = func(ctx context.Context, ref string) (ChatLocation, error) {
		s.mu.Lock()
		s.calls++
		rel, blocked, completed := s.release, s.blocked, s.completed
		s.mu.Unlock()
		if blocked != nil {
			blocked <- struct{}{}
		}
		if rel != nil {
			<-rel
		}
		s.mu.Lock()
		answer := s.answer
		s.mu.Unlock()
		var (
			loc ChatLocation
			err error
		)
		if answer == nil {
			err = fmt.Errorf("no answer scripted for %s", ref)
		} else {
			loc, err = answer(ref)
		}
		if completed != nil {
			completed <- struct{}{}
		}
		return loc, err
	}
	return s
}

func (s *stubLocator) setFacts(f Facts) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = f
}

func (s *stubLocator) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *stubLocator) advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = s.clock.Add(d)
}

// locatorFacts builds a small facts set with one reader CLI, one export CLI,
// one identity-only CLI and one non-resumable reader.
func locatorFacts() Facts {
	return newFacts([]CLI{
		{Name: "clio", Installed: true, Chat: Chat{ID: `^id-[a-z]+$`, Locate: ChatLocate{Reader: "clio"}}},
		{Name: "expen", Installed: true, Chat: Chat{ID: `^ex-[a-z]+$`, Locate: ChatLocate{Export: []string{"expen", "export", "--", "{id}"}}}},
		{Name: "noloc", Installed: true, Chat: Chat{ID: `^nl-[a-z]+$`}},
	})
}

func locAnswer(path string) func(string) (ChatLocation, error) {
	return func(ref string) (ChatLocation, error) {
		return ChatLocation{Chat: ref, Path: path, Kind: ChatKindFile}, nil
	}
}

// TestLocatorPathCachesFilesForDaemonLife: a found file answers forever from
// the cache — one gig run per ref, surviving a facts refresh.
func TestLocatorPathCachesFilesForDaemonLife(t *testing.T) {
	s := newStubLocator(t, locatorFacts())
	s.answer = locAnswer("/chats/id-one.jsonl")

	for range 2 {
		loc, err := s.Path(context.Background(), "clio:id-one")
		if err != nil || loc.Path != "/chats/id-one.jsonl" {
			t.Fatalf("Path = %+v, %v", loc, err)
		}
	}
	s.FactsRefreshed()
	if _, err := s.Path(context.Background(), "clio:id-one"); err != nil {
		t.Fatalf("Path after refresh: %v", err)
	}
	if got := s.callCount(); got != 1 {
		t.Errorf("gig ran %d times for a cached file, want 1", got)
	}
}

// TestLocatorPathNeverCachesExports: gig's export file is valid one hour, so
// every request resolves afresh.
func TestLocatorPathNeverCachesExports(t *testing.T) {
	s := newStubLocator(t, locatorFacts())
	s.answer = func(ref string) (ChatLocation, error) {
		return ChatLocation{Chat: ref, Path: "/state/exports/ex-one", Kind: ChatKindExport}, nil
	}
	for range 2 {
		if _, err := s.Path(context.Background(), "expen:ex-one"); err != nil {
			t.Fatalf("Path: %v", err)
		}
	}
	if got := s.callCount(); got != 2 {
		t.Errorf("gig ran %d times for an export, want 2", got)
	}
}

// TestLocatorPathErrorsNotCached: a failed resolution retries on the next
// request.
func TestLocatorPathErrorsNotCached(t *testing.T) {
	s := newStubLocator(t, locatorFacts())
	s.answer = func(string) (ChatLocation, error) {
		return ChatLocation{}, ErrChatNotFound
	}
	for range 2 {
		if _, err := s.Path(context.Background(), "clio:id-one"); !errors.Is(err, ErrChatNotFound) {
			t.Fatalf("Path error = %v", err)
		}
	}
	if got := s.callCount(); got != 2 {
		t.Errorf("gig ran %d times, want 2", got)
	}
}

// TestLocatorAvailableExportRule: an export CLI answers from facts alone —
// installed plus a grammar-matching id — and the export never runs on the
// tick.
func TestLocatorAvailableExportRule(t *testing.T) {
	s := newStubLocator(t, locatorFacts())
	s.answer = func(string) (ChatLocation, error) {
		t.Error("the export must never run from Available")
		return ChatLocation{}, nil
	}
	if !s.Available("expen:ex-one") {
		t.Error("installed export CLI with a matching id must be available")
	}
	if s.Available("expen:bad") {
		t.Error("an id failing the CLI's grammar must not be available")
	}
	notInstalled := locatorFacts()
	notInstalled.CLIs[1].Installed = false
	s2 := newStubLocator(t, notInstalled)
	if s2.Available("expen:ex-one") {
		t.Error("an uninstalled export CLI must not be available")
	}
}

// TestLocatorAvailableReaderProbe: a reader ref is false now, true after the
// background probe lands, and stays true across a facts refresh.
func TestLocatorAvailableReaderProbe(t *testing.T) {
	s := newStubLocator(t, locatorFacts())
	done := make(chan struct{})
	s.answer = func(ref string) (ChatLocation, error) {
		defer close(done)
		return locAnswer("/chats/id-one.jsonl")(ref)
	}

	if s.Available("clio:id-one") {
		t.Fatal("an uncached reader ref must be false on the tick it is first seen")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the background probe never ran")
	}
	if !s.Available("clio:id-one") {
		t.Error("a probed file must be available")
	}
	s.FactsRefreshed()
	if !s.Available("clio:id-one") {
		t.Error("a facts refresh must not clear found paths")
	}
	if got := s.callCount(); got != 1 {
		t.Errorf("gig ran %d times, want 1", got)
	}
}

// TestLocatorAvailableMissBackoff: a miss is not retried for 30 seconds, then
// it is.
func TestLocatorAvailableMissBackoff(t *testing.T) {
	s := newStubLocator(t, locatorFacts())
	s.mu.Lock()
	s.completed = make(chan struct{}, 4)
	s.mu.Unlock()
	s.answer = func(string) (ChatLocation, error) {
		return ChatLocation{}, ErrChatNotFound
	}
	s.Available("clio:id-one")
	// Wait for the probe to COMPLETE (not just start) — the miss is recorded
	// only then, and the backoff assertions read it.
	<-s.completed

	s.advance(20 * time.Second)
	s.Available("clio:id-one")
	if got := s.callCount(); got != 1 {
		t.Errorf("a miss was retried after 20s: %d calls", got)
	}
	s.advance(11 * time.Second)
	s.Available("clio:id-one")
	<-s.completed // the retried probe records its miss before the refresh leg

	// A facts refresh clears the miss, so the next tick probes again.
	s.FactsRefreshed()
	s.Available("clio:id-one")
	waitFor(t, func() bool { return s.callCount() == 3 })
}

// TestLocatorAvailableNoLocate: an identity-only CLI is never available and
// probes nothing.
func TestLocatorAvailableNoLocate(t *testing.T) {
	s := newStubLocator(t, locatorFacts())
	s.answer = func(string) (ChatLocation, error) {
		t.Error("an identity-only CLI must not trigger a gig run")
		return ChatLocation{}, nil
	}
	if s.Available("noloc:nl-one") {
		t.Error("an identity-only CLI must not be available")
	}
	if s.Available("unknown:x-id") {
		t.Error("an unknown CLI must not be available")
	}
	if s.Available("clio:../etc") {
		t.Error("a floor-failing ref must not be available")
	}
}

// TestLocatorAvailableFlightLimits: one probe per ref, at most four in flight;
// every call returns without waiting on the probes.
func TestLocatorAvailableFlightLimits(t *testing.T) {
	s := newStubLocator(t, locatorFacts())
	s.mu.Lock()
	s.release = make(chan struct{})
	s.blocked = make(chan struct{}, 8)
	s.completed = make(chan struct{}, 8)
	s.mu.Unlock()
	s.answer = func(ref string) (ChatLocation, error) {
		return ChatLocation{Chat: ref, Kind: ChatKindFile, Path: "/chats/x"}, nil
	}

	refs := []string{"clio:id-1", "clio:id-2", "clio:id-3", "clio:id-4", "clio:id-5", "clio:id-6"}
	start := time.Now()
	for _, ref := range refs {
		if s.Available(ref) {
			t.Fatal("an uncached reader ref must be false while its probe is in flight")
		}
	}
	// The same ref twice while in flight stays one probe.
	s.Available(refs[0])
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("Available blocked for %v on in-flight probes", elapsed)
	}
	// Exactly four probes started; two refs wait for a slot.
	for i := 0; i < 4; i++ {
		select {
		case <-s.blocked:
		case <-time.After(5 * time.Second):
			t.Fatal("a probe never started")
		}
	}
	select {
	case <-s.blocked:
		t.Fatal("a fifth probe started beyond the in-flight limit")
	case <-time.After(100 * time.Millisecond):
	}
	if got := s.callCount(); got != 4 {
		t.Errorf("probe calls = %d, want 4", got)
	}

	// Release the four in-flight probes and wait for them to finish before
	// the next tick — only then do the two waiting refs get their slot.
	close(s.release)
	for i := 0; i < 4; i++ {
		select {
		case <-s.completed:
		case <-time.After(5 * time.Second):
			t.Fatal("a probe never completed after release")
		}
	}
	for _, ref := range refs[4:] {
		if s.Available(ref) {
			t.Fatal("a waiting ref must be false on the tick that schedules it")
		}
	}
	for i := 0; i < 2; i++ {
		select {
		case <-s.completed:
		case <-time.After(5 * time.Second):
			t.Fatal("a waiting probe never ran after a slot freed")
		}
	}
	if got := s.callCount(); got != 6 {
		t.Errorf("probe calls = %d, want 6", got)
	}
}

// TestLocatorNilFactsGetter: a nil getter (an unwired locator) is
// availability-false and never panics.
func TestLocatorNilFactsGetter(t *testing.T) {
	l := NewChatLocator(nil)
	if l.Available("clio:id-one") {
		t.Error("a nil facts getter must not report availability")
	}
	if l.Available("") || l.Available("garbage") {
		t.Error("a nil facts getter must not report availability for any ref")
	}
}

// waitFor polls cond until it holds or the deadline passes.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition never held")
}

// TestLocatorAvailableAppliesCurrentCapability: a cached file serves Path for
// the daemon's life, but the derive tick's availability follows the CURRENT
// facts — removing the CLI's chat locator makes it unavailable even though
// Path still answers from the cache.
func TestLocatorAvailableAppliesCurrentCapability(t *testing.T) {
	s := newStubLocator(t, locatorFacts())
	s.answer = locAnswer("/chats/id-one.jsonl")
	if _, err := s.Path(context.Background(), "clio:id-one"); err != nil {
		t.Fatalf("Path: %v", err)
	}

	// The refreshed facts drop the CLI's chat locator entirely.
	without := locatorFacts()
	without.CLIs[0].Chat.Locate = ChatLocate{}
	s.setFacts(without)
	s.FactsRefreshed()
	if s.Available("clio:id-one") {
		t.Error("Available = true after the CLI lost its chat locator (the cache must not outvote the facts)")
	}
	// Path keeps serving the cached file — a request path answers from cache.
	if loc, err := s.Path(context.Background(), "clio:id-one"); err != nil || loc.Path != "/chats/id-one.jsonl" {
		t.Errorf("Path after capability removal = %+v, %v, want the cached file", loc, err)
	}
}

// TestLocatorExportUsesCurrentGrammar: the compiled chat.id grammar follows
// the facts — after a refresh the new grammar accepts and the old rejects,
// even though the old regex was compiled under the previous facts.
func TestLocatorExportUsesCurrentGrammar(t *testing.T) {
	old := locatorFacts()
	old.CLIs[1].Chat.ID = `^old-[a-z]+$`
	s := newStubLocator(t, old)
	if !s.Available("expen:old-one") {
		t.Fatal("the old grammar's id must be available")
	}
	if s.Available("expen:new-one") {
		t.Fatal("an id outside the old grammar must not be available")
	}

	fresh := locatorFacts()
	fresh.CLIs[1].Chat.ID = `^new-[a-z]+$`
	s.setFacts(fresh)
	s.FactsRefreshed()
	if !s.Available("expen:new-one") {
		t.Error("the refreshed grammar's id must be available")
	}
	if s.Available("expen:old-one") {
		t.Error("an id matching only the OLD grammar must not be available after the refresh")
	}
}
