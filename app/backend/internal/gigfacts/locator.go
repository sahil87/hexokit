package gigfacts

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"time"

	"hexokit/internal/gigsettings"
)

// missRetryDelay is how long a not-found reference stays unanswered before a
// background probe may run again: a chat written after the last probe is
// picked up within half a minute, and the derive tick never hammers gig.
const missRetryDelay = 30 * time.Second

// maxInFlightChatLookups bounds the locator's background probes: the derive
// tick can name many windows at once, and gig must never see a stampede.
const maxInFlightChatLookups = 4

// ChatLocator is the daemon's in-memory cache over gig chat path: one per
// daemon, beside the facts store. The derive tick (Available) never runs gig
// on the caller's goroutine — reader references resolve through bounded
// background probes whose results the next tick picks up — while request
// paths (Path) resolve synchronously, a cached file costing nothing.
//
// Caching rules (a chat's file does not move once it exists):
//   - a found file path is kept for the life of the daemon, surviving facts
//     refreshes;
//   - an export path is never cached (gig's export file is valid one hour);
//   - a miss is retried no sooner than missRetryDelay, and a facts refresh
//     clears misses (a refresh may carry definitions gig can newly resolve).
//
// Facts arrive through a getter, never a copied value, so a store refresh
// reaches the locator without a second wiring.
type ChatLocator struct {
	facts func() Facts
	// chatPath is the resolution seam (production: the package's ChatPath).
	// Tests substitute a counting stub.
	chatPath func(ctx context.Context, ref string) (ChatLocation, error)
	// now is the clock seam (production: time.Now), so the miss backoff is
	// testable without sleeps.
	now func() time.Time

	mu       sync.Mutex
	files    map[string]ChatLocation
	misses   map[string]time.Time
	flights  map[string]bool
	inFlight int
	// idRes caches each CLI's chat.id grammar compiled as gig wraps it (a
	// full-string match). Cleared on facts refresh alongside the misses.
	idRes map[string]*regexp.Regexp
}

// NewChatLocator builds a locator over a facts getter. A nil getter is the
// unwired state: nothing is available, every request resolves through gig.
func NewChatLocator(facts func() Facts) *ChatLocator {
	return NewChatLocatorResolved(facts, ChatPath)
}

// NewChatLocatorResolved is NewChatLocator with an explicit resolver — the
// seam other packages' tests use to drive the locator's caching and
// availability rules without a gig binary. Production code uses
// NewChatLocator.
func NewChatLocatorResolved(facts func() Facts, resolve func(ctx context.Context, ref string) (ChatLocation, error)) *ChatLocator {
	return &ChatLocator{
		facts:    facts,
		chatPath: resolve,
		now:      time.Now,
		files:    map[string]ChatLocation{},
		misses:   map[string]time.Time{},
		flights:  map[string]bool{},
		idRes:    map[string]*regexp.Regexp{},
	}
}

// Path resolves ref for a request path: a cached file answers with no gig
// run; anything else resolves synchronously through gig (an OpenCode window
// runs the export once per request — its price today). Found files are
// cached; exports and errors are not.
func (l *ChatLocator) Path(ctx context.Context, ref string) (ChatLocation, error) {
	l.mu.Lock()
	loc, cached := l.files[ref]
	l.mu.Unlock()
	if cached {
		return loc, nil
	}
	loc, err := l.chatPath(ctx, ref)
	if err != nil {
		return ChatLocation{}, err
	}
	if loc.Kind == ChatKindFile {
		l.mu.Lock()
		l.files[ref] = loc
		delete(l.misses, ref)
		l.mu.Unlock()
	}
	return loc, nil
}

// Available answers, without ever running gig on the caller's goroutine,
// whether ref names a conversation the daemon can read. A reference failing
// the floor, an unknown CLI, or a CLI with no chat locator is false. An
// export CLI answers from facts alone (installed plus a grammar-matching id);
// the export never runs on the tick. A reader CLI is true once its file is
// cached; otherwise a single-flight background probe is scheduled (at most
// maxInFlightChatLookups in flight) and false is returned for now — the next
// derive picks the result up. A miss suppresses probes for missRetryDelay.
func (l *ChatLocator) Available(ref string) bool {
	if !ValidChatRef(ref) {
		return false
	}
	if l.facts == nil {
		return false
	}
	// The CURRENT facts gate everything, including a cached file: a refresh
	// that removes the CLI's chat locator makes it unavailable, even though
	// Path keeps serving the cached file (a request path is promise-free).
	cli, ok := l.facts().CLI(ref[:strings.IndexByte(ref, ':')])
	if !ok {
		return false
	}
	if cli.Chat.Locate.Reader == "" && len(cli.Chat.Locate.Export) == 0 {
		return false
	}
	if len(cli.Chat.Locate.Export) > 0 {
		// The cheap rule the OpenCode ConversationChecker held: installed and
		// an id its grammar accepts. The export itself is request-priced.
		if !cli.Installed {
			return false
		}
		return l.idMatches(cli, ref)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if _, cached := l.files[ref]; cached {
		return true
	}
	if miss, missed := l.misses[ref]; missed && l.now().Sub(miss) < missRetryDelay {
		return false
	}
	if l.flights[ref] || l.inFlight >= maxInFlightChatLookups {
		return false
	}
	l.flights[ref] = true
	l.inFlight++
	go l.probe(ref)
	return false
}

// probe is the background resolution Available schedules. It runs on its own
// context (never the derive tick's) bounded by the chat client's timeout, and
// records what it found: a file is cached for the daemon's life, anything
// else is a miss under the backoff.
func (l *ChatLocator) probe(ref string) {
	ctx, cancel := context.WithTimeout(context.Background(), gigsettings.RefreshTimeout)
	defer cancel()
	loc, err := l.chatPath(ctx, ref)

	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.flights, ref)
	l.inFlight--
	if err == nil && loc.Kind == ChatKindFile {
		l.files[ref] = loc
		delete(l.misses, ref)
		return
	}
	l.misses[ref] = l.now()
}

// FactsRefreshed clears misses (a refresh may carry definitions that can
// newly resolve) but never found paths — a chat's file does not move.
func (l *ChatLocator) FactsRefreshed() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.misses = map[string]time.Time{}
	l.idRes = map[string]*regexp.Regexp{}
}

// idMatches reports whether ref's id half passes the CLI's chat.id grammar,
// compiled as gig wraps it (a full-string match). Compiled regexes are keyed
// by the GRAMMAR, not the CLI name: a check that captured the previous facts
// can only publish an entry under the previous grammar, which the refreshed
// facts never read — so a stale regex can never outlive its facts.
func (l *ChatLocator) idMatches(cli CLI, ref string) bool {
	grammar := cli.Chat.ID
	l.mu.Lock()
	re := l.idRes[grammar]
	l.mu.Unlock()
	if re == nil {
		compiled, err := regexp.Compile(`^(?:` + grammar + `)$`)
		if err != nil {
			return false
		}
		l.mu.Lock()
		if existing := l.idRes[grammar]; existing != nil {
			re = existing
		} else {
			l.idRes[grammar] = compiled
			re = compiled
		}
		l.mu.Unlock()
	}
	return re.MatchString(ref[strings.IndexByte(ref, ':')+1:])
}
