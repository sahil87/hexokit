package announce

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	telemetry "github.com/sahil87/shll/src/telemetry"
)

func TestRegistryInvariants(t *testing.T) {
	seen := make(map[string]bool)
	bareRelease := regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	for _, entry := range Registry() {
		if !ValidNoticeID(entry.ID) || seen[entry.ID] {
			t.Errorf("invalid or repeated notice ID %q", entry.ID)
		}
		seen[entry.ID] = true
		if _, ok := releaseParts(entry.Since); !ok || !bareRelease.MatchString(entry.Since) {
			t.Errorf("invalid notice release %q", entry.Since)
		}
		if _, err := ParseKind(string(entry.Kind)); err != nil {
			t.Error(err)
		}
		// The body has room for a consent notice's full facts: who sends, what,
		// how often, under which ID, from when, and how to turn it off.
		if utf8.RuneCountInString(entry.Title) > 60 || utf8.RuneCountInString(entry.Body) > 640 || len(entry.Links) > 2 {
			t.Errorf("notice %q exceeds copy or link limits", entry.ID)
		}
		for _, link := range entry.Links {
			parsed, err := url.Parse(link.Href)
			if !strings.HasPrefix(link.Href, "?") && (err != nil || parsed.Scheme != "https" || parsed.Host == "") {
				t.Errorf("invalid notice href %q", link.Href)
			}
		}
	}
	if _, err := ParseKind("post"); err == nil {
		t.Fatal("unrecognized kind accepted")
	}
}

func TestTelemetryNotice(t *testing.T) {
	entries := Registry()
	if len(entries) != 1 {
		t.Fatalf("registry contains %d notices, want 1", len(entries))
	}
	notice := entries[0]
	if notice.ID != TelemetryNoticeID || notice.ID == "telemetry-notice" || notice.Kind != KindMustSee {
		t.Errorf("notice ID and kind = %q, %q; marks on the retired notice must not carry over", notice.ID, notice.Kind)
	}
	if !ValidNoticeID(notice.ID) || len(notice.Links) > 2 {
		t.Errorf("notice %q with %d links does not fit what clients accept", notice.ID, len(notice.Links))
	}
	// The same facts as the toolkit's terminal notice: who sends, what and how
	// often, the shared ID, the delay, and both ways to turn it off for every tool.
	facts := append(telemetry.Tools(),
		"once", "name and version", "OS and CPU type", "how it was installed",
		"random ID shared by the shll tools on this machine", "No names, paths, commands or content",
		"24 hours", "shll telemetry disable", "DO_NOT_TRACK=1")
	// The terminal notice is hard-wrapped.
	toolkit := strings.ToLower(strings.Join(strings.Fields(telemetry.Notice), " "))
	inApp := strings.ToLower(strings.Join(strings.Fields(notice.Body), " "))
	for _, fact := range facts {
		fact = strings.ToLower(fact)
		if !strings.Contains(toolkit, fact) {
			t.Errorf("the toolkit notice no longer states %q; revise the in-app notice with it", fact)
		}
		if !strings.Contains(inApp, fact) {
			t.Errorf("in-app notice does not state %q", fact)
		}
	}
	wantLinks := []Link{
		{Label: "Details and public numbers", Href: telemetry.Dashboard},
		{Label: "Settings", Href: "?settings=all/telemetry.enabled"},
	}
	if !strings.Contains(telemetry.Notice, telemetry.Dashboard) || !slices.Equal(notice.Links, wantLinks) {
		t.Errorf("notice links = %v, want %v", notice.Links, wantLinks)
	}
}

func TestNoticeMarksAndExternalEdits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "announcements.json")
	s := NewStore(path, []Entry{
		{ID: "older", Since: "3.9.9", Kind: KindMustSee},
		{ID: "newer", Since: "3.10.0", Kind: KindMustSee},
	})
	now := time.Date(2026, 12, 5, 13, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	notices, posts, _ := s.Snapshot()
	if len(notices) != 2 || notices[0].ID != "newer" || notices[0].Dismissed || len(posts) != 0 {
		t.Fatalf("unexpected fresh state: %v, %v", notices, posts)
	}
	if err := s.MarkShown("newer"); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(saved), now.Format(time.RFC3339)) {
		t.Fatalf("missing saved timestamp: %s, %v", saved, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("state file must be 0600: %v, %v", info, err)
	}
	first := now
	now = now.Add(time.Hour)
	if err := s.MarkShown("newer"); err != nil {
		t.Fatal(err)
	}
	if err := s.Dismiss("newer"); err != nil {
		t.Fatal(err)
	}
	if err := s.Dismiss("older"); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.FirstShownAt("newer"); !ok || !got.Equal(first) {
		t.Fatalf("first-shown was overwritten: %v", got)
	}
	if got, ok := s.FirstShownAt("older"); !ok || !got.Equal(now) {
		t.Fatalf("dismissal did not set first-shown: %v", got)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	if err := s.Dismiss("newer"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatalf("repeat dismissal changed file: %v", err)
	}
	notices, _, _ = s.Snapshot()
	if !notices[0].Dismissed || !notices[1].Dismissed {
		t.Fatalf("dismissals missing: %v", notices)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"posts":{"3.26":{"read_at":"2026-12-05T13:00:00Z"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	notices, posts, _ = s.Snapshot()
	if notices[0].Dismissed || len(posts) != 1 || posts[0] != "3.26" {
		t.Fatalf("ignored external edit: %v, %v", notices, posts)
	}
	if _, ok := s.FirstShownAt("newer"); ok {
		t.Fatal("first-shown survived external replacement")
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"posts":{`), 0600); err != nil {
		t.Fatal(err)
	}
	notices, posts, _ = s.Snapshot()
	if notices[0].Dismissed || len(posts) != 0 {
		t.Fatalf("corrupt state did not reset: %v, %v", notices, posts)
	}
}

func TestPostMarksCappedAndIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "announcements.json")
	s := NewStore(path, Registry())
	now := time.Date(2026, 12, 5, 13, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	for minor := 0; minor <= maxPostMarks; minor++ {
		now = now.Add(time.Second)
		if err := s.MarkRead(fmt.Sprintf("3.%d", minor)); err != nil {
			t.Fatal(err)
		}
	}
	st, err := s.load()
	if err != nil || len(st.Posts) != maxPostMarks {
		t.Fatalf("got %d marks, err %v", len(st.Posts), err)
	}
	if _, ok := st.Posts["3.0"]; ok {
		t.Fatal("oldest mark survived eviction")
	}
	last := fmt.Sprintf("3.%d", maxPostMarks)
	if got := st.Posts[last].ReadAt; !got.Equal(now) {
		t.Fatalf("last mark not saved: %v", got)
	}
	now = now.Add(time.Hour)
	if err := s.MarkRead(last); err != nil {
		t.Fatal(err)
	}
	after, err := s.load()
	if err != nil || after.Posts[last] != st.Posts[last] {
		t.Fatalf("repeat read changed the mark: %v", err)
	}
}

func TestParsePostIDAndMinor(t *testing.T) {
	for id, want := range map[string]string{
		"3.26": "3.26", "3.26-b1": "3.26", "123.1234": "123.1234",
		"1234.2": "", "3.12345": "", "3.26-": "", "3.26-A": "", "3.26.1": "",
		"3.26-updatedupdateme": "3.26", "3.26-updatedupdateme12": "", "../3.26": "", "3.26\n": "",
	} {
		if got, ok := ParsePostID(id); got != want || ok != (want != "") {
			t.Errorf("ParsePostID(%q) = %q, %v; want %q", id, got, ok, want)
		}
	}
	for id, want := range map[string]bool{
		WelcomePostID: true, "3.26": true, "3.26-b1": true,
		"Welcome": false, "welcome-b": false, "hello": false, "0.0-welcome": true, "": false,
	} {
		if got := ValidPostID(id); got != want {
			t.Errorf("ValidPostID(%q) = %v; want %v", id, got, want)
		}
	}
	if _, ok := ParsePostID(WelcomePostID); ok {
		t.Error("ParsePostID must stay release-only")
	}
	for version, want := range map[string]string{"v3.26.2": "3.26", "3.26.0-rc.1+test": "3.26", "dev": "", "3.26.bad": ""} {
		if got := MinorVersion(version); got != want {
			t.Errorf("MinorVersion(%q) = %q; want %q", version, got, want)
		}
	}
}

func TestConcurrentStoresPreserveBothPostMarks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "announcements.json")
	first, second := NewStore(path, Registry()), NewStore(path, Registry())
	loaded, release := make(chan struct{}), make(chan struct{})
	first.now = func() time.Time {
		close(loaded)
		<-release
		return time.Now()
	}

	firstDone, secondDone := make(chan error, 1), make(chan error, 1)
	go func() { firstDone <- first.MarkRead("3.26") }()
	select {
	case <-loaded:
	case err := <-firstDone:
		close(release)
		t.Fatalf("first writer did not reach the update: %v", err)
	}
	go func() { secondDone <- second.MarkRead("3.27") }()
	select {
	case err := <-secondDone:
		close(release)
		<-firstDone
		t.Fatalf("second writer returned while the first held the transaction: %v", err)
	case <-time.After(100 * time.Millisecond):
		close(release)
	}
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-secondDone; err != nil {
		t.Fatal(err)
	}
	_, posts, _ := NewStore(path, Registry()).Snapshot()
	if len(posts) != 2 || !slices.Contains(posts, "3.26") || !slices.Contains(posts, "3.27") {
		t.Fatalf("both acknowledged reads must survive: %v", posts)
	}
}

func TestPostMarkRequiresReadTimestamp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "announcements.json")
	data := `{"schema":1,"posts":{"3.26":{"read_at":"2026-12-05T13:00:00Z"},"3.27":{},"3.28":{"read_at":null},"3.29":{"read_at":"0001-01-01T00:00:00Z"}}}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewStore(path, Registry())
	_, posts, _ := s.Snapshot()
	if !slices.Equal(posts, []string{"3.26"}) {
		t.Fatalf("only the timestamped mark should be readable: %v", posts)
	}
	now := time.Date(2026, 12, 5, 14, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if err := s.MarkRead("3.27"); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var st state
	if err := json.Unmarshal(saved, &st); err != nil {
		t.Fatal(err)
	}
	if !st.Posts["3.27"].ReadAt.Equal(now) || st.Posts["3.26"].ReadAt.IsZero() {
		t.Fatalf("repair must persist a new timestamp and preserve valid marks: %s", saved)
	}
}

func savedState(t *testing.T, path string) state {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var st state
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestFirstMarkArmsWelcome(t *testing.T) {
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	marks := map[string]func(*Store) error{
		"shown":   func(s *Store) error { return s.MarkShown(TelemetryNoticeID) },
		"dismiss": func(s *Store) error { return s.Dismiss(TelemetryNoticeID) },
		"read":    func(s *Store) error { return s.MarkRead("3.26") },
	}
	for name, mark := range marks {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "announcements.json")
			s := NewStore(path, Registry())
			s.now = func() time.Time { return now }
			if _, _, welcome := s.Snapshot(); welcome {
				t.Fatal("an absent file must not report a pending welcome")
			}
			if err := mark(s); err != nil {
				t.Fatal(err)
			}
			st := savedState(t, path)
			if st.WelcomePendingAt == nil || !st.WelcomePendingAt.Equal(now) {
				t.Fatalf("first mark must arm the welcome post in the same write: %+v", st)
			}
			if _, _, welcome := s.Snapshot(); !welcome {
				t.Fatal("snapshot must report the pending welcome")
			}
		})
	}
}

func TestExistingMarksNeverArmWelcome(t *testing.T) {
	for name, data := range map[string]string{
		"notice entry": `{"schema":1,"entries":{"telemetry-notice":{"first_shown_at":"2026-12-05T13:00:00Z"}}}`,
		"post mark":    `{"schema":1,"posts":{"3.26":{"read_at":"2026-12-05T13:00:00Z"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "announcements.json")
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			s := NewStore(path, Registry())
			if err := s.Dismiss(TelemetryNoticeID); err != nil {
				t.Fatal(err)
			}
			if err := s.MarkRead("3.27"); err != nil {
				t.Fatal(err)
			}
			if st := savedState(t, path); st.WelcomePendingAt != nil {
				t.Fatalf("an upgrader with marks must not arm the welcome post: %+v", st)
			}
			if _, _, welcome := s.Snapshot(); welcome {
				t.Fatal("snapshot reported a welcome that was never armed")
			}
		})
	}
}

func TestWelcomeReadClearsPendingAndEvictionDoesNotRearm(t *testing.T) {
	path := filepath.Join(t.TempDir(), "announcements.json")
	s := NewStore(path, Registry())
	now := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if err := s.MarkShown(TelemetryNoticeID); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if err := s.MarkRead(WelcomePostID); err != nil {
		t.Fatal(err)
	}
	st := savedState(t, path)
	if st.WelcomePendingAt != nil || !st.Posts[WelcomePostID].ReadAt.Equal(now) {
		t.Fatalf("welcome read must record the mark and clear the flag in one write: %+v", st)
	}
	if _, posts, welcome := s.Snapshot(); welcome || !slices.Contains(posts, WelcomePostID) {
		t.Fatalf("snapshot after welcome read = %v, %v", posts, welcome)
	}
	for minor := 0; minor < maxPostMarks; minor++ {
		now = now.Add(time.Second)
		if err := s.MarkRead(fmt.Sprintf("3.%d", minor)); err != nil {
			t.Fatal(err)
		}
	}
	st = savedState(t, path)
	if _, kept := st.Posts[WelcomePostID]; kept || len(st.Posts) != maxPostMarks {
		t.Fatalf("expected the welcome mark to be evicted by the cap: %d marks", len(st.Posts))
	}
	if st.WelcomePendingAt != nil {
		t.Fatal("cap eviction re-armed the welcome post")
	}
}

func TestWelcomeReadClearsPendingWhenMarkAlreadyExists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "announcements.json")
	data := `{"schema":1,"posts":{"welcome":{"read_at":"2026-12-05T13:00:00Z"}},"welcome_pending_at":"2026-12-05T12:00:00Z"}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	s := NewStore(path, Registry())
	if err := s.MarkRead(WelcomePostID); err != nil {
		t.Fatal(err)
	}
	if st := savedState(t, path); st.WelcomePendingAt != nil {
		t.Fatalf("a repeat welcome read must still clear the flag: %+v", st)
	}
}
