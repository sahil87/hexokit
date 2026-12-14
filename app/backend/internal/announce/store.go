package announce

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"hexokit/internal/filelock"
	"hexokit/internal/fsatomic"
)

const (
	stateSchema   = 1
	maxPostMarks  = 64
	stateLockWait = 2 * time.Second
)

var ErrUnknownNotice = errors.New("unknown announcement")
var ErrInvalidPost = errors.New("invalid post ID")

type noticeMark struct {
	FirstShownAt *time.Time `json:"first_shown_at,omitempty"`
	DismissedAt  *time.Time `json:"dismissed_at,omitempty"`
}

type postMark struct {
	ReadAt time.Time `json:"read_at"`
}

type state struct {
	Schema  int                   `json:"schema"`
	Entries map[string]noticeMark `json:"entries"`
	Posts   map[string]postMark   `json:"posts"`
	// WelcomePendingAt is armed by the first mark ever written and cleared
	// only by reading the welcome post, so evicting that read mark later
	// cannot bring the post back.
	WelcomePendingAt *time.Time `json:"welcome_pending_at,omitempty"`
}

type Notice struct {
	Entry
	Dismissed bool `json:"dismissed"`
}

type Store struct {
	path    string
	entries []Entry
	now     func() time.Time
}

func NewStore(path string, entries []Entry) *Store {
	return &Store{path: path, entries: newestFirst(entries), now: time.Now}
}

func (s *Store) FirstShownAt(id string) (time.Time, bool) {
	st, _ := s.load()
	at := st.Entries[id].FirstShownAt
	if at == nil {
		return time.Time{}, false
	}
	return *at, true
}

// Snapshot returns every notice, newest release first, the current read
// marks, and whether the welcome post is pending, all from one load.
func (s *Store) Snapshot() (notices []Notice, postsRead []string, welcome bool) {
	st, _ := s.load()
	notices = make([]Notice, 0, len(s.entries))
	for _, entry := range s.entries {
		entry.Links = append([]Link{}, entry.Links...)
		notices = append(notices, Notice{Entry: entry, Dismissed: st.Entries[entry.ID].DismissedAt != nil})
	}
	return notices, newestPostMarks(st.Posts), st.WelcomePendingAt != nil
}

func (s *Store) MarkShown(id string) error { return s.markNotice(id, false) }

func (s *Store) Dismiss(id string) error { return s.markNotice(id, true) }

func (s *Store) markNotice(id string, dismiss bool) error {
	if !ValidNoticeID(id) || !slices.ContainsFunc(s.entries, func(entry Entry) bool { return entry.ID == id }) {
		return ErrUnknownNotice
	}
	return s.update(func(st *state, now time.Time) bool {
		mark := st.Entries[id]
		if mark.FirstShownAt != nil && (!dismiss || mark.DismissedAt != nil) {
			return false
		}
		if mark.FirstShownAt == nil {
			mark.FirstShownAt = &now
		}
		if dismiss && mark.DismissedAt == nil {
			mark.DismissedAt = &now
		}
		st.Entries[id] = mark
		return true
	})
}

func (s *Store) MarkRead(id string) error {
	if !ValidPostID(id) {
		return ErrInvalidPost
	}
	return s.update(func(st *state, now time.Time) bool {
		changed := false
		if id == WelcomePostID && st.WelcomePendingAt != nil {
			st.WelcomePendingAt = nil
			changed = true
		}
		if _, exists := st.Posts[id]; !exists {
			st.Posts[id] = postMark{ReadAt: now}
			changed = true
		}
		return changed
	})
}

func newestPostMarks(posts map[string]postMark) []string {
	ids := make([]string, 0, len(posts))
	for id := range posts {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		if order := posts[b].ReadAt.Compare(posts[a].ReadAt); order != 0 {
			return order
		}
		return cmp.Compare(a, b)
	})
	return ids
}

func (s *Store) load() (state, error) {
	var st state
	data, err := os.ReadFile(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return st, err
	}
	if err != nil || json.Unmarshal(data, &st) != nil || st.Schema != stateSchema {
		st = state{Schema: stateSchema}
	}
	if st.Entries == nil {
		st.Entries = make(map[string]noticeMark)
	}
	if st.Posts == nil {
		st.Posts = make(map[string]postMark)
	}
	for id, mark := range st.Posts {
		if mark.ReadAt.IsZero() {
			delete(st.Posts, id)
		}
	}
	if len(st.Posts) > maxPostMarks {
		for _, id := range newestPostMarks(st.Posts)[maxPostMarks:] {
			delete(st.Posts, id)
		}
	}
	return st, nil
}

func (s *Store) update(change func(*state, time.Time) bool) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// The parent inode survives atomic replacements of announcements.json.
	lock, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer lock.Close()

	ctx, cancel := context.WithTimeout(context.Background(), stateLockWait)
	defer cancel()
	if err := filelock.Exclusive(ctx, lock); err != nil {
		return err
	}

	st, err := s.load()
	if err != nil {
		return err
	}
	now := s.now().UTC()
	// A state with no marks (absent, reset or unreadable file) treats its first
	// mark as a fresh install and arms the welcome post in the same write. The
	// flag is discarded with the rest of the write when the change is a no-op.
	if len(st.Entries) == 0 && len(st.Posts) == 0 && st.WelcomePendingAt == nil {
		st.WelcomePendingAt = &now
	}
	if !change(&st, now) {
		return nil
	}
	if len(st.Posts) > maxPostMarks {
		for _, id := range newestPostMarks(st.Posts)[maxPostMarks:] {
			delete(st.Posts, id)
		}
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return fsatomic.WriteFile(s.path, append(data, '\n'), 0600)
}
