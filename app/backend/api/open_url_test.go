package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"rk/internal/push"
	"rk/internal/tmux"
)

func TestOpenURLShowsBeforeRespondingAndNotifiesViewer(t *testing.T) {
	router, s := NewTestRouterAndServer(slog.Default(), &mockSessionFetcher{}, &mockTmuxOps{}, "test-host")
	s.initSSEHub()
	hub := s.sseHub
	other := &stateConn{ch: make(chan hubEvent, 2)}
	target := &stateConn{ch: make(chan hubEvent, 2)}
	hub.stateConns[other] = true
	hub.stateConns[target] = true
	hub.clients["work"] = []*sseClient{{server: "work", ch: target.ch}}

	origPane, origShow, origPush := openURLPaneWindow, openURLWebAddShow, openURLPush
	t.Cleanup(func() { openURLPaneWindow, openURLWebAddShow, openURLPush = origPane, origShow, origPush })
	openURLPaneWindow = func(_ context.Context, pane, server string) (string, string, error) {
		if pane != "%12" || server != "work" {
			t.Errorf("pane lookup = %q, %q", pane, server)
		}
		return "@5", "agent tab", nil
	}
	openURLPush = func(context.Context, string, string, string) (push.NotifyResult, error) {
		t.Error("push sent despite a viewer subscribed to work")
		return push.NotifyResult{}, nil
	}
	for _, full := range []bool{false, true} {
		written := false
		openURLWebAddShow = func(_ context.Context, win, server, url, root string) (int, bool, error) {
			if written || win != "@5" || server != "work" || url != "/proxy/4321/report?p=1" || root != "" {
				t.Fatalf("unexpected mutation: %v %q %q %q %q", written, win, server, url, root)
			}
			written = true
			if full {
				return 0, false, tmux.ErrWebTabsFull
			}
			return 1, true, nil
		}
		const raw = "http://localhost:4321/report?p=1"
		rec := postWebVerb(t, router, "/api/windows/@5/open-url", `{"pane":"%12","server":"work","url":"`+raw+`"}`)
		if rec.Code != http.StatusOK || !written {
			t.Fatalf("status %d, attempted write %v: %s", rec.Code, written, rec.Body)
		}
		var receipt struct{ Shown bool }
		if err := json.Unmarshal(rec.Body.Bytes(), &receipt); err != nil || receipt.Shown == full {
			t.Errorf("receipt = %s, err %v", rec.Body, err)
		}
		for _, conn := range []*stateConn{other, target} {
			select {
			case ev := <-conn.ch:
				var frame struct{ Data openURLNotice }
				err := json.Unmarshal(ev.renderEnvelope(), &frame)
				notice := frame.Data
				if ev.typ != "open-url" || err != nil || notice.Server != "work" ||
					notice.WindowID != "@5" || notice.TabName != "agent tab" || notice.Host != "localhost" ||
					(full && notice.FullURL != raw) || (!full && notice.FullURL != "") {
					t.Errorf("notice = %+v, event = %q, err = %v", notice, ev.typ, err)
				}
			default:
				t.Fatal("missing open-url event")
			}
		}
	}
}

func TestOpenURLPushWhenTargetServerHasNoSubscribers(t *testing.T) {
	router, s := NewTestRouterAndServer(slog.Default(), &mockSessionFetcher{}, &mockTmuxOps{}, "test-host")
	s.initSSEHub()
	s.sseHub.stateConns[&stateConn{ch: make(chan hubEvent, 1)}] = true
	origPane, origShow, origPush := openURLPaneWindow, openURLWebAddShow, openURLPush
	t.Cleanup(func() { openURLPaneWindow, openURLWebAddShow, openURLPush = origPane, origShow, origPush })
	openURLPaneWindow = func(context.Context, string, string) (string, string, error) {
		return "@5", "agent tab", nil
	}
	openURLWebAddShow = func(context.Context, string, string, string, string) (int, bool, error) { return 1, false, nil }
	pushed := make(chan string, 1)
	openURLPush = func(_ context.Context, _, body, path string) (push.NotifyResult, error) {
		pushed <- body + " " + path
		return push.NotifyResult{}, nil
	}
	rec := postWebVerb(t, router, "/api/windows/@5/open-url", `{"pane":"%12","server":"work","url":"https://example.test"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("push request failed: %s", rec.Body)
	}
	select {
	case got := <-pushed:
		if got != "Agent opened example.test in agent tab /work/5" {
			t.Errorf("push = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no push")
	}
}

func TestOpenURLValidatesBeforeWriting(t *testing.T) {
	origPane, origShow := openURLPaneWindow, openURLWebAddShow
	t.Cleanup(func() { openURLPaneWindow, openURLWebAddShow = origPane, origShow })
	lookups := 0
	openURLPaneWindow = func(context.Context, string, string) (string, string, error) {
		lookups++
		return "@6", "other tab", nil
	}
	openURLWebAddShow = func(context.Context, string, string, string, string) (int, bool, error) {
		t.Error("invalid request reached tmux write")
		return 0, false, errors.New("unexpected write")
	}
	router := newTestRouter(&mockSessionFetcher{}, &mockTmuxOps{})
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"wrong", `{"pane":"%12","server":"work","url":"https://example.test"}`, http.StatusBadRequest},
		{"@5", `{"pane":"%12","server":"../work","url":"https://example.test"}`, http.StatusBadRequest},
		{"@5", `{"pane":"@12","server":"work","url":"https://example.test"}`, http.StatusBadRequest},
		{"@5", `{"pane":"%12","server":"work","url":"javascript:alert(1)"}`, http.StatusBadRequest},
		{"@5", `{"pane":"%12","server":"work","url":"file://remote/tmp/index.html"}`, http.StatusBadRequest},
		{"@5", `{"pane":"%12","server":"work","url":"https://example.test"}`, http.StatusNotFound},
	} {
		rec := postWebVerb(t, router, "/api/windows/"+tc.path+"/open-url", tc.body)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), "error") {
			t.Errorf("%s %s → %d: %s", tc.path, tc.body, rec.Code, rec.Body)
		}
	}
	if lookups != 1 {
		t.Errorf("pane lookup ran %d times, want one", lookups)
	}
}
