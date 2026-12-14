package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hexokit/internal/push"
	"hexokit/internal/tailnet"
)

// isolatePush points state-home persistence at a throwaway HOME so push tests
// neither read nor clobber the developer's real ~/.local/state/hexokit files.
func isolatePush(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
}

func TestPushVAPIDPublicKey_returnsKey(t *testing.T) {
	isolatePush(t)
	router := newTestRouter(&mockSessionFetcher{}, &mockTmuxOps{})

	req := httptest.NewRequest(http.MethodGet, "/api/push/vapid-public-key", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var result map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result["key"] == "" {
		t.Error("expected non-empty 'key' field in vapid-public-key response")
	}
}

func TestPushSubscribe_storesValid(t *testing.T) {
	isolatePush(t)
	router := newTestRouter(&mockSessionFetcher{}, &mockTmuxOps{})

	body := `{"endpoint":"https://push.example/x","keys":{"p256dh":"p","auth":"a"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/push/subscribe", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var result map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result["status"] != "ok" {
		t.Errorf("status field = %q, want %q", result["status"], "ok")
	}
}

func TestPushSubscribe_rejectsInvalid(t *testing.T) {
	isolatePush(t)
	router := newTestRouter(&mockSessionFetcher{}, &mockTmuxOps{})

	cases := []string{
		`not json`,
		`{"endpoint":"","keys":{"p256dh":"p","auth":"a"}}`,
		`{"endpoint":"https://e","keys":{"p256dh":"","auth":""}}`,
	}
	for _, body := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/push/subscribe", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %q: status = %d, want %d", body, rec.Code, http.StatusBadRequest)
		}
	}
}

func TestNotify_emptyBodyRejected(t *testing.T) {
	isolatePush(t)
	router := newTestRouter(&mockSessionFetcher{}, &mockTmuxOps{})

	for _, body := range []string{`{}`, `{"body":""}`, `{"body":"   "}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/notify", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %q: status = %d, want %d", body, rec.Code, http.StatusBadRequest)
		}
	}
}

func TestNotify_noSubscriptionsReturnsSummary(t *testing.T) {
	isolatePush(t)
	s := &Server{
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		sessions: &mockSessionFetcher{},
		tmux:     &mockTmuxOps{},
		hostname: "test-host",
	}
	s.initSSEHub()
	conn := newTestStateConn(s.sseHub, "notify-client", 16)
	s.sseHub.replayGlobalSlots(conn)
	t.Cleanup(func() { s.sseHub.dropStateConn(conn) })
	router := s.buildRouter()

	// No subscriptions stored → fan-out is a no-op, returns {sent:0, pruned:0}.
	req := httptest.NewRequest(http.MethodPost, "/api/notify", strings.NewReader(`{"body":"hi"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var result struct {
		Sent   int `json:"sent"`
		Pruned int `json:"pruned"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result.Sent != 0 || result.Pruned != 0 {
		t.Errorf("summary = %+v, want {0,0}", result)
	}

	frames := decodeEnvelopes(drainFrames(conn.ch))
	var payload notifyPayload
	found := false
	for _, frame := range frames {
		if rawStr(frame, "type") != "notify" {
			continue
		}
		found = true
		if err := json.Unmarshal(frame["data"], &payload); err != nil {
			t.Fatalf("decode notify event: %v", err)
		}
	}
	if !found {
		t.Fatal("connected state client received no notify event")
	}
	if payload.Title != "HexoKit" || payload.Body != "hi" || payload.URL != "" {
		t.Errorf("notify payload = %+v", payload)
	}
}

func TestNotify_URLValidationAndCanonicalPush(t *testing.T) {
	isolatePush(t)
	_, s := NewTestRouterAndServer(slog.Default(), &mockSessionFetcher{}, &mockTmuxOps{}, "test-host")
	s.listenPort = 6123
	s.SetTailnet(&mockTailnetController{status: tailnet.Status{CanonicalURL: "https://hk-loom2.tail1234.ts.net"}})
	s.initSSEHub()
	conn := newTestStateConn(s.sseHub, "notify-url-client", 16)
	s.sseHub.replayGlobalSlots(conn)
	t.Cleanup(func() { s.sseHub.dropStateConn(conn) })

	var pushedURL string
	origPush := pushNotifyFn
	pushNotifyFn = func(_ context.Context, _, _, pushURL string) (push.NotifyResult, error) {
		pushedURL = pushURL
		return push.NotifyResult{Sent: 1}, nil
	}
	t.Cleanup(func() { pushNotifyFn = origPush })
	router := s.buildRouter()

	// Relative path: broadcast stays relative, Web Push gets canonical origin.
	req := httptest.NewRequest(http.MethodPost, "/api/notify", strings.NewReader(`{"body":"ready","url":"/hexokit/12"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("relative url status = %d: %s", rec.Code, rec.Body.String())
	}
	if pushedURL != "https://hk-loom2.tail1234.ts.net/hexokit/12" {
		t.Errorf("relative pushedURL = %q", pushedURL)
	}
	var gotBroadcast notifyPayload
	for _, f := range decodeEnvelopes(drainFrames(conn.ch)) {
		if rawStr(f, "type") == "notify" {
			_ = json.Unmarshal(f["data"], &gotBroadcast)
		}
	}
	if gotBroadcast.URL != "/hexokit/12" {
		t.Errorf("broadcast URL = %q, want /hexokit/12", gotBroadcast.URL)
	}

	// Self-origin and canonical-origin absolute URLs are accepted and split cleanly.
	for _, absURL := range []string{
		"http://127.0.0.1:6123/hexokit/15?tab=cron",
		"https://hk-loom2.tail1234.ts.net/hexokit/15?tab=cron",
	} {
		pushedURL = ""
		req = httptest.NewRequest(http.MethodPost, "/api/notify", strings.NewReader(`{"body":"ready","url":"`+absURL+`"}`))
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("self/canonical url %q status = %d: %s", absURL, rec.Code, rec.Body.String())
		}
		if pushedURL != "https://hk-loom2.tail1234.ts.net/hexokit/15?tab=cron" {
			t.Errorf("abs pushedURL for %q = %q", absURL, pushedURL)
		}
		for _, f := range decodeEnvelopes(drainFrames(conn.ch)) {
			if rawStr(f, "type") == "notify" {
				_ = json.Unmarshal(f["data"], &gotBroadcast)
			}
		}
		if gotBroadcast.URL != "/hexokit/15?tab=cron" {
			t.Errorf("abs broadcast URL for %q = %q", absURL, gotBroadcast.URL)
		}
	}

	// Hostile / foreign-origin URLs return 400 and never fire push or broadcast.
	for _, badURL := range []string{
		"//evil.example/x",
		"https://hk-loom2.tail1234.ts.net//evil.example/x",
		"http://127.0.0.1:6123//evil.example/x",
		"javascript:alert(1)",
		"https://user:pass@hk-loom2.tail1234.ts.net/hexokit/12",
		"https://evil.example/hexokit/12",
		"/hexokit/12\n",
	} {
		pushedURL = "untouched"
		b, _ := json.Marshal(map[string]string{"body": "hi", "url": badURL})
		req = httptest.NewRequest(http.MethodPost, "/api/notify", strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("bad url %q status = %d, want 400", badURL, rec.Code)
		}
		if pushedURL != "untouched" {
			t.Errorf("bad url %q fired push (%q)", badURL, pushedURL)
		}
		if len(drainFrames(conn.ch)) != 0 {
			t.Errorf("bad url %q broadcast notify", badURL)
		}
	}
}
