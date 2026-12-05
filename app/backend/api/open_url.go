package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"rk/internal/present"
	"rk/internal/push"
	"rk/internal/tmux"
	"rk/internal/validate"
)

const maxOpenURLBody = 64 << 10

type openURLRequest struct {
	URL    string `json:"url"`
	Pane   string `json:"pane"`
	Server string `json:"server"`
}

type openURLNotice struct {
	Server   string `json:"server"`
	WindowID string `json:"windowId"`
	TabName  string `json:"tabName"`
	Host     string `json:"host"`
	FullURL  string `json:"fullUrl,omitempty"`
}

var (
	openURLPaneWindow = tmux.WindowForPane
	openURLWebAddShow = tmux.WebAddShow
	openURLPush       = push.Notify
)

func (s *Server) handleOpenURL(w http.ResponseWriter, r *http.Request) {
	windowID, ok := parseWindowID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid window ID")
		return
	}
	var body openURLRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxOpenURLBody)).Decode(&body); err != nil ||
		!tmux.ValidPaneID(body.Pane) || validate.ValidateServerName(body.Server) != "" {
		writeError(w, http.StatusBadRequest, "Expected a URL, pane ID and server name")
		return
	}
	arg, host, err := present.BrowseTarget(body.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	target, err := present.ParseTargetWithOrigins(arg, "", []string{requestOrigin(r)})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	webURL := target.URL(body.Server, target.Root, webNowFn)
	if errMsg := validate.ValidateWebTabURL(webURL); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tab, full, err := s.showOpenURL(ctx, body, windowID, webURL, target.Root)
	if err != nil {
		if errors.Is(err, errOpenURLPaneWindow) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	notice := openURLNotice{Server: body.Server, WindowID: windowID, TabName: tab, Host: host}
	if full {
		notice.FullURL = body.URL
	}
	s.deliverOpenURL(notice)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "shown": !full})
}

var errOpenURLPaneWindow = errors.New("calling pane does not belong to the window")

func (s *Server) showOpenURL(ctx context.Context, req openURLRequest, windowID, webURL, root string) (tab string, full bool, err error) {
	s.layoutWriteMu.Lock()
	defer s.layoutWriteMu.Unlock()
	id, tab, err := openURLPaneWindow(ctx, req.Pane, req.Server)
	if err != nil {
		return "", false, fmt.Errorf("%w: %w", errOpenURLPaneWindow, err)
	}
	if id != windowID {
		return "", false, errOpenURLPaneWindow
	}
	if tab == "" {
		tab = windowID
	}
	_, _, err = openURLWebAddShow(ctx, windowID, req.Server, webURL, root)
	if errors.Is(err, tmux.ErrWebTabsFull) {
		return tab, true, nil
	}
	return tab, false, err
}

func (s *Server) deliverOpenURL(notice openURLNotice) {
	s.initSSEHub()
	if notice.FullURL == "" {
		s.sseHub.wake(notice.Server)
	}
	if s.sseHub.broadcastOpenURL(notice) {
		return
	}
	body := fmt.Sprintf("Agent opened %s in %s", notice.Host, notice.TabName)
	if notice.FullURL != "" {
		body = fmt.Sprintf("Web strip is full in %s. Agent link: %s", notice.TabName, notice.FullURL)
	}
	path := waitingPushURL(notice.Server, notice.WindowID)
	notify := openURLPush
	go func() {
		if _, err := notify(context.Background(), "Agent link", body, path); err != nil {
			s.logger.Warn("agent link push failed", "error", err)
		}
	}()
}
