package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hexokit/internal/present"
	"hexokit/internal/push"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"
)

const (
	maxOpenURLBody = 64 << 10
	// Even with JSON escaping (up to six bytes per input byte), these
	// fields leave space for the notification envelope and push encryption.
	openURLPushHostMax = 255
	openURLPushTabMax  = 80
	openURLPushLinkMax = 256
)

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
	// Compare and publish tmux's own spelling: "@00" names the same window as
	// the "@0" the pane lookup returns.
	windowID, err := tmux.CanonicalWindowID(windowID)
	if err != nil {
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
	if strings.HasPrefix(webURL, "/") {
		if original, err := url.Parse(body.URL); err == nil {
			webURL = restoreBrowserURLParts(webURL, original)
		}
	}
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
	writeJSON(w, http.StatusOK, struct {
		OK    bool   `json:"ok"`
		Shown bool   `json:"shown"`
		URL   string `json:"url,omitempty"`
	}{true, !full, notice.FullURL})
}

// restoreBrowserURLParts puts back the browser fragment that present
// normalization leaves out of a relative target; it is part of slot identity,
// so distinct fragment destinations stay distinct tabs. A file URL's query is
// not kept: present serves files by path and owns their query for its
// cache-buster, which it re-parses on refresh and slot comparison.
func restoreBrowserURLParts(webURL string, original *url.URL) string {
	if original.Fragment != "" {
		webURL += "#" + original.EscapedFragment()
	}
	return webURL
}

var errOpenURLPaneWindow = errors.New("calling pane does not belong to the window")

func (s *Server) showOpenURL(ctx context.Context, req openURLRequest, windowID, webURL, root string) (tab string, full bool, err error) {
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
	body := openURLPushBody(notice)
	path := waitingPushURLWithOrigin(s.CanonicalOrigin(), notice.Server, notice.WindowID)
	notify := openURLPush
	go func() {
		if _, err := notify(context.Background(), "Agent link", body, path); err != nil {
			s.logger.Warn("agent link push failed", "error", err)
		}
	}()
}

func openURLPushBody(notice openURLNotice) string {
	host := truncatePushField(notice.Host, openURLPushHostMax)
	tab := truncatePushField(notice.TabName, openURLPushTabMax)
	if notice.FullURL == "" {
		return fmt.Sprintf("Agent opened %s in %s", host, tab)
	}
	link := truncatePushField(notice.FullURL, openURLPushLinkMax)
	return fmt.Sprintf("Web strip is full in %s. Agent link from %s: %s", tab, host, link)
}

func truncatePushField(value string, limit int) string {
	const ellipsis = "…"
	if len(value) <= limit {
		return value
	}
	return strings.ToValidUTF8(value[:limit-len(ellipsis)], "") + ellipsis
}
