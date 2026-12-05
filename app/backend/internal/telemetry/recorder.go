package telemetry

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"time"

	"rk/internal/clientkind"
	"rk/internal/settings"
)

// Recorder tracks the active connections and the kinds observed under the
// current telemetry preference.
type Recorder struct {
	mu          sync.Mutex
	connected   map[clientkind.Kind]int
	connections uint64
	day         string
	seen        []clientkind.Kind
	wake        chan struct{}

	enabled    bool
	readFailed bool
	optedOut   bool
}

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
	if err == nil && r.enabled {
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
	_ = r.refresh(now)
	if r.connected[kind] <= 1 {
		delete(r.connected, kind)
	} else {
		r.connected[kind]--
	}
	optedOut := r.optedOut
	r.mu.Unlock()
	if optedOut {
		r.signal()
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
		connections: r.connections, enabled: r.enabled,
	}, err
}

func (r *Recorder) takeOptOut() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	optedOut := r.optedOut
	r.optedOut = false
	return optedOut
}

// markOptOut latches a committed opt-out even if the setting is turned on
// again before the sender next reads it.
func (r *Recorder) markOptOut() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.observeOptOut()
}

func (r *Recorder) observeOptOut() {
	r.enabled = false
	r.seen = nil
	r.optedOut = true
}

// canSend checks consent at the transport boundary. Only connection events
// and scheduler snapshots can advance the recorder's observation day.
func (r *Recorder) canSend() (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.refreshPreference()
	return err == nil && r.enabled && !r.optedOut, err
}

func (r *Recorder) refresh(now time.Time) error {
	if err := r.refreshPreference(); err != nil {
		return err
	}
	if day := now.UTC().Format(time.DateOnly); day > r.day {
		r.day = day
		r.seen = nil
		if r.enabled {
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
	if !enabled {
		r.observeOptOut()
	} else if !r.enabled || r.readFailed {
		r.collectActive()
	}
	r.enabled, r.readFailed = enabled, false
	return nil
}

func (r *Recorder) collectActive() {
	r.seen = mergeKinds(r.seen, slices.SortedFunc(maps.Keys(r.connected), compareKinds))
}

func compareKinds(a, b clientkind.Kind) int {
	return cmp.Or(cmp.Compare(a.Surface, b.Surface), cmp.Compare(a.OS, b.OS),
		cmp.Compare(a.Browser, b.Browser), cmp.Compare(a.Form, b.Form))
}

func addKind(kinds []clientkind.Kind, kind clientkind.Kind) []clientkind.Kind {
	if len(kinds) == maxClients || slices.Contains(kinds, kind) || !kind.Valid() {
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
