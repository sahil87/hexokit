package telemetry

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"time"

	"hexokit/internal/clientkind"
	"hexokit/internal/settings"
)

// Recorder tracks the active connections and the kinds observed on the
// current UTC day while HexoKit's telemetry switch is on. The sender removes
// what was seen while the machine-wide switch was, or may have been, off.
type Recorder struct {
	mu          sync.Mutex
	connected   map[clientkind.Kind]int
	connections uint64
	day         string
	seen        []clientkind.Kind
	wake        chan struct{}

	// enabled is HexoKit's own switch as last read from its settings.
	enabled    bool
	readFailed bool
}

func (r *Recorder) recording() bool { return r.enabled && !r.readFailed }

func newRecorder() *Recorder {
	return &Recorder{
		connected: make(map[clientkind.Kind]int),
		wake:      make(chan struct{}, 1),
	}
}

func (r *Recorder) Connected(kind clientkind.Kind) {
	r.connect(time.Now(), kind)
}

func (r *Recorder) connect(now time.Time, kind clientkind.Kind) {
	if !kind.Valid() {
		return
	}
	r.mu.Lock()
	err := r.refresh(now)
	r.connected[kind]++
	r.connections++
	if err == nil && r.recording() {
		r.seen = addKind(r.seen, kind)
	}
	r.mu.Unlock()
	r.signal()
}

func (r *Recorder) signal() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Recorder) Disconnected(kind clientkind.Kind) {
	r.disconnect(time.Now(), kind)
}

func (r *Recorder) disconnect(now time.Time, kind clientkind.Kind) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = r.refresh(now)
	if r.connected[kind] <= 1 {
		delete(r.connected, kind)
	} else {
		r.connected[kind]--
	}
}

type observation struct {
	day         string
	clients     []clientkind.Kind
	active      bool
	connections uint64
	enabled     bool
}

func (r *Recorder) snapshot(now time.Time) (observation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.refresh(now)
	return observation{
		day: r.day, clients: slices.Clone(r.seen), active: len(r.connected) != 0,
		connections: r.connections, enabled: r.recording(),
	}, err
}

// discard forgets the day's kinds: the machine-wide switch is off.
func (r *Recorder) discard() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = nil
}

// resync keeps only the kinds of clients still connected. A client that has
// left may have been seen while the machine-wide switch was off.
func (r *Recorder) resync() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = nil
	if r.recording() {
		r.collectActive()
	}
}

// canSend re-reads HexoKit's switch at the transport boundary, so an opt-out
// committed after the step's snapshot is still honoured.
func (r *Recorder) canSend() (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.refreshPreference()
	return err == nil && r.recording(), err
}

func (r *Recorder) refresh(now time.Time) error {
	if err := r.refreshPreference(); err != nil {
		return err
	}
	if day := now.UTC().Format(time.DateOnly); day > r.day {
		r.day = day
		r.seen = nil
		if r.recording() {
			r.collectActive()
		}
	}
	return nil
}

func (r *Recorder) refreshPreference() error {
	enabled, err := settings.LoadTelemetryPreference()
	if err != nil {
		r.readFailed = true
		return err
	}
	was := r.recording()
	r.enabled, r.readFailed = enabled, false
	r.reconcile(was)
	return nil
}

// reconcile discards the day's kinds while HexoKit's switch is off and, when
// recording resumes, counts the clients that are still connected.
func (r *Recorder) reconcile(was bool) {
	if !r.enabled {
		r.seen = nil
		return
	}
	if r.recording() && !was {
		r.collectActive()
	}
}

func (r *Recorder) collectActive() {
	r.seen = mergeKinds(r.seen, slices.SortedFunc(maps.Keys(r.connected), compareKinds))
}

func compareKinds(a, b clientkind.Kind) int {
	return cmp.Or(cmp.Compare(a.Surface, b.Surface), cmp.Compare(a.OS, b.OS),
		cmp.Compare(a.Browser, b.Browser), cmp.Compare(a.Form, b.Form))
}

func addKind(kinds []clientkind.Kind, kind clientkind.Kind) []clientkind.Kind {
	if slices.Contains(kinds, kind) || !kind.Valid() {
		return kinds
	}
	return append(kinds, kind)
}

func mergeKinds(acknowledged, observed []clientkind.Kind) []clientkind.Kind {
	kinds := slices.Clone(acknowledged)
	for _, kind := range observed {
		kinds = addKind(kinds, kind)
	}
	return kinds
}
