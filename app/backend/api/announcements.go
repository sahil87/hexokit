package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"hexokit/internal/announce"
	"hexokit/internal/settings"
)

type announcementsPayload struct {
	Minor     string            `json:"minor"`
	WhatsNew  bool              `json:"whats_new"`
	Entries   []announce.Notice `json:"entries"`
	PostsRead []string          `json:"posts_read"`
	Welcome   bool              `json:"welcome"`
}

// SetAnnouncements wires the store before the daemon accepts connections.
func (s *Server) SetAnnouncements(store *announce.Store) {
	s.announcements = store
	s.refreshAnnouncements(false)
}

func (s *Server) refreshAnnouncements(force bool) {
	if s.announcements == nil {
		return
	}
	// Order snapshot publication across connect, settings commits and mark
	// commits. Each publication reads both durable sources within this lock.
	s.announcementsMu.Lock()
	defer s.announcementsMu.Unlock()
	entries, posts, welcome := s.announcements.Snapshot()
	payload := announcementsPayload{
		Minor: announce.MinorVersion(s.version), WhatsNew: settings.Load().WhatsNew,
		Entries: entries, PostsRead: posts, Welcome: welcome,
	}
	s.initSSEHub()
	s.sseHub.broadcastAnnouncements(payload, force)
}

func (h *sseHub) broadcastAnnouncements(payload announcementsPayload, force bool) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	data := string(encoded)
	ev := preRendered(hubEvent{kind: kindGlobal, typ: "announcements", data: data})

	h.mu.Lock()
	defer h.mu.Unlock()
	if force || h.cachedAnnouncementsJSON != data {
		h.cachedAnnouncementsJSON = data
		h.broadcastGlobalLocked(ev)
	}
}

func (s *Server) handleAnnouncementShown(w http.ResponseWriter, r *http.Request) {
	s.handleAnnouncementMark(w, r, (*announce.Store).MarkShown)
}

func (s *Server) handleAnnouncementDismiss(w http.ResponseWriter, r *http.Request) {
	s.handleAnnouncementMark(w, r, (*announce.Store).Dismiss)
}

func (s *Server) handleAnnouncementRead(w http.ResponseWriter, r *http.Request) {
	s.handleAnnouncementMark(w, r, (*announce.Store).MarkRead)
}

func (s *Server) handleAnnouncementMark(w http.ResponseWriter, r *http.Request, mark func(*announce.Store, string) error) {
	if s.announcements == nil {
		writeError(w, http.StatusServiceUnavailable, "announcement state unavailable")
		return
	}
	switch err := mark(s.announcements, chi.URLParam(r, "id")); {
	case errors.Is(err, announce.ErrUnknownNotice):
		writeError(w, http.StatusNotFound, "unknown announcement")
	case errors.Is(err, announce.ErrInvalidPost):
		writeError(w, http.StatusBadRequest, "invalid post ID")
	case err != nil:
		s.logger.Error("failed to save announcement", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save announcement")
	default:
		s.refreshAnnouncements(true)
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}
