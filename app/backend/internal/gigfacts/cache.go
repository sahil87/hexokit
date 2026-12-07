package gigfacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"rk/internal/apphome"
	"rk/internal/fsatomic"
	"rk/internal/gigsettings"
)

// cacheVersion is the seed cache's own format version. It is bumped when the
// cached shape changes, never when gig changes (that is the identity block).
// Version 2 added the can/chat/start_prompt rows; a version-1 (KA-era) cache
// lacks them and would answer every capability question as false, so it is
// refused and re-read.
const cacheVersion = 2

// cacheFileName is the seed cache under the state home.
const cacheFileName = "gig-facts.json"

// ErrCacheUnusable reports a seed cache that cannot stand in for a gig read:
// missing, unreadable, a different cache format, or written for another gig
// executable.
var ErrCacheUnusable = errors.New("gig facts cache unusable")

// Identity is the gig executable the facts were read from: the resolved path,
// its size and its modification time. A brew upgrade changes the resolved
// Cellar path, so an identity comparison notices an upgrade without running
// gig.
type Identity struct {
	Path  string    `json:"path"`
	Size  int64     `json:"size"`
	Mtime time.Time `json:"mtime"`
}

// Equal reports whether two identities name the same gig build.
func (i Identity) Equal(o Identity) bool {
	return i.Path == o.Path && i.Size == o.Size && i.Mtime.Equal(o.Mtime)
}

// CurrentIdentity resolves the gig on PATH to the executable behind any
// symlinks. A missing gig is gigsettings.ErrNotInstalled.
func CurrentIdentity() (Identity, error) {
	path, err := exec.LookPath("gig")
	if err != nil {
		return Identity{}, gigsettings.ErrNotInstalled
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	info, err := os.Stat(path)
	if err != nil {
		return Identity{}, err
	}
	return Identity{Path: path, Size: info.Size(), Mtime: info.ModTime()}, nil
}

// CachePath is `<state home>/gig-facts.json`.
func CachePath() (string, error) {
	dir, err := apphome.StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, cacheFileName), nil
}

// cacheDoc is the on-disk seed cache. CLIs is a pointer so a document that
// omits the array entirely is distinguishable from one that stores an empty
// list — the former is unusable and must fall through to a gig read.
type cacheDoc struct {
	Cache int      `json:"cache"`
	Gig   Identity `json:"gig"`
	CLIs  *[]CLI   `json:"clis"`
}

// WriteCache writes the facts and the identity of the gig they came from,
// atomically. A failed write is not fatal to callers: the cache is an
// optimization, never a source of truth.
func WriteCache(f Facts, id Identity) error {
	path, err := CachePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	clis := f.CLIs
	data, err := json.Marshal(cacheDoc{Cache: cacheVersion, Gig: id, CLIs: &clis})
	if err != nil {
		return err
	}
	return fsatomic.WriteFile(path, data, 0o644)
}

// readCacheFile reads and decodes the seed cache, refusing a different cache
// format. It never runs gig.
func readCacheFile() (cacheDoc, error) {
	path, err := CachePath()
	if err != nil {
		return cacheDoc{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cacheDoc{}, fmt.Errorf("%w: %v", ErrCacheUnusable, err)
	}
	var doc cacheDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return cacheDoc{}, fmt.Errorf("%w: %v", ErrCacheUnusable, err)
	}
	if doc.Cache != cacheVersion {
		return cacheDoc{}, fmt.Errorf("%w: cache format %d", ErrCacheUnusable, doc.Cache)
	}
	if doc.CLIs == nil {
		return cacheDoc{}, fmt.Errorf("%w: no clis array", ErrCacheUnusable)
	}
	return doc, nil
}

// ReadCache reads the seed cache without checking its identity and without
// ever running gig. It is the hook writer's path: a hook fire may use whatever
// the last write left behind, and no cache means no facts (never a gig run).
func ReadCache() (Facts, error) {
	doc, err := readCacheFile()
	if err != nil {
		return Facts{}, err
	}
	return newFacts(*doc.CLIs), nil
}

// LoadCache reads the seed cache only when it was written for the gig
// executable currently on PATH. It never runs gig.
func LoadCache() (Facts, error) {
	id, err := CurrentIdentity()
	if err != nil {
		return Facts{}, err
	}
	doc, err := readCacheFile()
	if err != nil {
		return Facts{}, err
	}
	if !doc.Gig.Equal(id) {
		return Facts{}, fmt.Errorf("%w: written for %s", ErrCacheUnusable, doc.Gig.Path)
	}
	return newFacts(*doc.CLIs), nil
}

// Load is the CLI verbs' read: a matching seed cache answers without running
// gig; otherwise gig runs once and the cache is rewritten. A cache write
// failure never fails the read.
func Load(ctx context.Context) (Facts, error) {
	if facts, err := LoadCache(); err == nil {
		return facts, nil
	}
	facts, id, err := readAndIdentify(ctx)
	if err != nil {
		return Facts{}, err
	}
	_ = WriteCache(facts, id)
	return facts, nil
}

// readAndIdentify reads through gig and captures the identity of the executable
// the read used.
func readAndIdentify(ctx context.Context) (Facts, Identity, error) {
	id, idErr := CurrentIdentity()
	if idErr != nil {
		return Facts{}, Identity{}, idErr
	}
	facts, err := Read(ctx)
	if err != nil {
		return Facts{}, Identity{}, err
	}
	return facts, id, nil
}

// Store is the daemon's process-wide facts holder: one atomically swapped Facts
// value plus the identity it was read from.
type Store struct {
	facts atomic.Pointer[Facts]
	mu    sync.Mutex
	id    Identity
	// refreshMu serializes the whole refresh: read, cache write, identity,
	// store swap and the caller's apply. Without it an older refresh could
	// publish after a newer one and leave consumers on stale facts while the
	// identity looked current.
	refreshMu sync.Mutex
	// missing records whether the last refresh found no gig on PATH. It lets
	// capability gates answer "gig is required" (the install hint) instead of
	// "this CLI cannot be located" when a daemon started without gig holds
	// empty facts.
	missing atomic.Bool
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{} }

// Get returns the current facts (zero when nothing has been loaded).
func (s *Store) Get() Facts {
	if f := s.facts.Load(); f != nil {
		return *f
	}
	return Facts{}
}

// Set replaces the facts without touching the cache.
func (s *Store) Set(f Facts) {
	s.facts.Store(&f)
}

// Refresh re-reads through gig, rewrites the cache and swaps the facts in,
// then calls apply (the caller's consumer update) — all under one lock so the
// cache, the identity, the store and every consumer see the same read. The
// cache write is best-effort; a failed write never fails the refresh.
// Concurrent refreshes run in order; the last one wins everywhere. A nil apply
// skips the consumer step (tests read the store directly).
func (s *Store) Refresh(ctx context.Context, apply func(Facts)) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	facts, id, err := readAndIdentify(ctx)
	if err != nil {
		if errors.Is(err, gigsettings.ErrNotInstalled) {
			s.missing.Store(true)
		}
		return err
	}
	s.missing.Store(false)
	_ = WriteCache(facts, id)
	s.mu.Lock()
	s.id = id
	s.mu.Unlock()
	s.Set(facts)
	if apply != nil {
		apply(facts)
	}
	return nil
}

// GigMissing reports whether the last refresh found no gig on PATH (a store
// that never refreshed reports false).
func (s *Store) GigMissing() bool { return s.missing.Load() }

// Seed loads a matching seed cache into the store, without running gig. It
// reports whether a cache was usable.
func (s *Store) Seed() bool {
	facts, err := LoadCache()
	if err != nil {
		return false
	}
	id, err := CurrentIdentity()
	if err != nil {
		return false
	}
	s.mu.Lock()
	s.id = id
	s.mu.Unlock()
	s.Set(facts)
	return true
}

// IdentityChanged reports whether the gig on PATH differs from the executable
// the current facts were read from (a missing gig is not a change). A store
// with no identity recorded reports true.
func (s *Store) IdentityChanged() bool {
	id, err := CurrentIdentity()
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id.Path == "" {
		return true
	}
	return !s.id.Equal(id)
}
