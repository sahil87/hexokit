package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"

	"hexokit/internal/announce"
)

func announcementTestServer(t *testing.T, version string, entries []announce.Entry) *Server {
	t.Helper()
	isolateSettings(t)
	s := &Server{logger: slog.Default(), sessions: &mockSessionFetcher{}, tmux: &mockTmuxOps{}, version: version}
	s.SetAnnouncements(announce.NewStore(filepath.Join(t.TempDir(), "announcements.json"), entries))
	return s
}

func readAnnouncements(t *testing.T, sc *stateConn) announcementsPayload {
	t.Helper()
	for _, frame := range decodeEnvelopes(drainFrames(sc.ch)) {
		if rawStr(frame, "type") != "announcements" || rawStr(frame, "kind") != kindGlobal {
			continue
		}
		var payload announcementsPayload
		if err := json.Unmarshal(frame["data"], &payload); err != nil {
			t.Fatal(err)
		}
		return payload
	}
	t.Fatal("missing announcements event")
	return announcementsPayload{}
}

func TestAnnouncementRoutesAndBroadcast(t *testing.T) {
	s := announcementTestServer(t, "v3.26.1", []announce.Entry{{ID: "notice", Since: "3.26.0", Kind: announce.KindMustSee}})
	router := s.buildRouter()
	hub := s.sseHub
	one := newTestStateConn(hub, "one", 32)
	two := newTestStateConn(hub, "two", 32)
	for _, conn := range []*stateConn{one, two} {
		hub.replayGlobalSlots(conn)
		t.Cleanup(func() { hub.dropStateConn(conn) })
		initial := readAnnouncements(t, conn)
		if initial.Minor != "3.26" || !initial.WhatsNew || len(initial.Entries) != 1 || initial.Entries[0].Dismissed ||
			initial.PostsRead == nil || initial.Entries[0].Links == nil || initial.Welcome {
			t.Fatalf("initial replay: %+v", initial)
		}
	}
	for _, tc := range []struct {
		path string
		code int
	}{
		{"unknown/shown", http.StatusNotFound},
		{"UPPER/shown", http.StatusNotFound},
		{"missing/dismiss", http.StatusNotFound},
		{"posts/dismiss", http.StatusNotFound},
		{"posts/3.26.0/read", http.StatusBadRequest},
		{"posts/hello/read", http.StatusBadRequest},
		{"posts/Welcome/read", http.StatusBadRequest},
		{"posts/3.26-rc/read", http.StatusOK},
		{"notice/shown", http.StatusOK},
		{"notice/dismiss", http.StatusOK},
	} {
		rec := postJSON(t, router, "/api/announcements/"+tc.path, "")
		if rec.Code != tc.code {
			t.Fatalf("POST %s = %d, want %d: %s", tc.path, rec.Code, tc.code, rec.Body)
		}
		if tc.code != http.StatusOK {
			continue
		}
		for _, conn := range []*stateConn{one, two} {
			payload := readAnnouncements(t, conn)
			if len(payload.PostsRead) != 1 || payload.PostsRead[0] != "3.26-rc" ||
				payload.Entries[0].Dismissed != (tc.path == "notice/dismiss") || !payload.Welcome {
				t.Fatalf("broadcast after %s: %+v", tc.path, payload)
			}
		}
	}
	if _, ok := s.announcements.FirstShownAt("notice"); !ok {
		t.Fatal("shown route lost its durable timestamp")
	}
	if rec := postJSON(t, router, "/api/settings", `{"announcements.whats_new":false}`); rec.Code != http.StatusOK {
		t.Fatalf("settings commit: %s", rec.Body)
	}
	if readAnnouncements(t, one).WhatsNew || readAnnouncements(t, two).WhatsNew {
		t.Fatal("settings commit did not update the slot")
	}
}

func TestAnnouncementsDevReplay(t *testing.T) {
	s := announcementTestServer(t, "dev", announce.Registry())
	hub := s.sseHub
	sc := newTestStateConn(hub, "dev", 32)
	hub.replayGlobalSlots(sc)
	t.Cleanup(func() { hub.dropStateConn(sc) })
	payload := readAnnouncements(t, sc)
	if payload.Minor != "" || !payload.WhatsNew || payload.PostsRead == nil {
		t.Fatalf("dev payload: %+v", payload)
	}
	if len(payload.Entries) != 1 || payload.Entries[0].ID != announce.TelemetryNoticeID || payload.Entries[0].Dismissed {
		t.Fatalf("fresh dev notices: %+v", payload.Entries)
	}
}

func TestAnnouncementWelcomeReadClearsSlot(t *testing.T) {
	s := announcementTestServer(t, "v3.26.1", announce.Registry())
	router := s.buildRouter()
	hub := s.sseHub
	sc := newTestStateConn(hub, "welcome", 32)
	hub.replayGlobalSlots(sc)
	t.Cleanup(func() { hub.dropStateConn(sc) })
	if readAnnouncements(t, sc).Welcome {
		t.Fatal("a fresh store must not report a pending welcome before any mark")
	}
	if rec := postJSON(t, router, "/api/announcements/"+announce.TelemetryNoticeID+"/shown", ""); rec.Code != http.StatusOK {
		t.Fatalf("shown: %d %s", rec.Code, rec.Body)
	}
	if !readAnnouncements(t, sc).Welcome {
		t.Fatal("the first-ever mark must broadcast welcome: true")
	}
	rec := postJSON(t, router, "/api/announcements/posts/"+announce.WelcomePostID+"/read", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"status\":\"ok\"}\n" {
		t.Fatalf("welcome read = %d %q", rec.Code, rec.Body)
	}
	payload := readAnnouncements(t, sc)
	if payload.Welcome || len(payload.PostsRead) != 1 || payload.PostsRead[0] != announce.WelcomePostID {
		t.Fatalf("slot after welcome read: %+v", payload)
	}
}
