package telemetry

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"time"

	"rk/internal/clientkind"
)

// Recorder tracks state-socket clients. Socket callbacks do only in-memory
// work. The sender can coalesce wake-ups without dropping any observed kind.
type Recorder struct {
	mu          sync.Mutex
	connected   map[clientkind.Kind]int
	connections uint64
	day         string
	seen        []clientkind.Kind
	wake        chan struct{}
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
	r.rollover(now)
	r.connected[kind]++
	r.connections++
	r.seen = addKind(r.seen, kind)
	r.mu.Unlock()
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
	r.rollover(now)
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
}

func (r *Recorder) snapshot(now time.Time) observation {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rollover(now)
	return observation{r.day, slices.Clone(r.seen), len(r.connected) != 0, r.connections}
}

func (r *Recorder) rollover(now time.Time) {
	day := now.UTC().Format(time.DateOnly)
	if day == r.day {
		return
	}
	r.day = day
	r.seen = slices.SortedFunc(maps.Keys(r.connected), compareKinds)
	if len(r.seen) > maxClients {
		r.seen = r.seen[:maxClients]
	}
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
