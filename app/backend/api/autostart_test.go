package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"hexokit/internal/daemon/autostart"
)

func autostartRequest(t *testing.T, probe func(context.Context) (autostart.Status, error), method string) *httptest.ResponseRecorder {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	router, s := NewTestRouterAndServer(logger, nil, nil, "test-host")
	s.autostartStatusFn = probe
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, "/api/daemon/autostart", nil))
	return rec
}

func autostartPostRequest(t *testing.T, setter func(context.Context, bool) (autostart.Status, error), body string) *httptest.ResponseRecorder {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	router, s := NewTestRouterAndServer(logger, nil, nil, "test-host")
	s.autostartSetFn = setter
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/daemon/autostart", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	return rec
}

func TestDaemonAutostartSupported(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name        string
		status      autostart.Status
		wantSummary string
		wantStartAt string
	}{
		{"boot", autostart.Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: autostart.StartsAtBoot, Linger: &yes}, autostart.SummaryOnBoot, autostart.StartsAtBoot},
		{"lingering off", autostart.Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: autostart.StartsAtLogin, Linger: &no}, autostart.SummaryLingerOff, autostart.StartsAtLogin},
		{"lingering unknown", autostart.Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: autostart.StartsAtLogin}, autostart.SummaryLingerUnknown, autostart.StartsAtLogin},
		{"macOS login only", autostart.Status{Platform: "darwin", Registered: true, Enabled: true, StartsAt: autostart.StartsAtLogin}, autostart.SummaryLoginNotBoot, autostart.StartsAtLogin},
		{"registered but disabled", autostart.Status{Platform: "linux", Registered: true, StartsAt: autostart.StartsAtLogin}, autostart.SummaryDisabled, autostart.StartsAtLogin},
		{"off", autostart.Status{}, autostart.SummaryOff, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := autostartRequest(t, func(context.Context) (autostart.Status, error) { return tc.status, nil }, http.MethodGet)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
			var body struct {
				Supported bool           `json:"supported"`
				Summary   string         `json:"summary"`
				Status    map[string]any `json:"status"`
				Error     *string        `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if !body.Supported || body.Summary != tc.wantSummary {
				t.Errorf("supported=%v summary=%q, want true %q", body.Supported, body.Summary, tc.wantSummary)
			}
			if got := body.Status["starts_at"]; got != tc.wantStartAt {
				t.Errorf("status.starts_at = %v, want %q", got, tc.wantStartAt)
			}
			if body.Status["registered"] != tc.status.Registered {
				t.Errorf("status.registered = %v, want %v", body.Status["registered"], tc.status.Registered)
			}
			if body.Error != nil {
				t.Errorf("error = %q on a supported response", *body.Error)
			}
		})
	}
}

func TestDaemonAutostartProbeError(t *testing.T) {
	rec := autostartRequest(t, func(context.Context) (autostart.Status, error) {
		return autostart.Status{}, errors.New("daemon autostart is not supported on darwin (supported: linux)")
	}, http.MethodGet)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (unavailable is data)", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["supported"] != false || body["summary"] != "unavailable" {
		t.Errorf("body = %v", body)
	}
	if body["error"] != "daemon autostart is not supported on darwin (supported: linux)" {
		t.Errorf("error = %v", body["error"])
	}
	if _, ok := body["status"]; ok {
		t.Errorf("unsupported response carries status: %v", body)
	}
}

func TestDaemonAutostartPostEnableAndDisable(t *testing.T) {
	yes := true
	cases := []struct {
		name        string
		body        string
		wantEnabled bool
		status      autostart.Status
		wantSummary string
	}{
		{
			name:        "enable linux",
			body:        `{"enabled":true}`,
			wantEnabled: true,
			status:      autostart.Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: autostart.StartsAtBoot, Linger: &yes},
			wantSummary: autostart.SummaryOnBoot,
		},
		{
			name:        "enable macos",
			body:        `{"enabled":true}`,
			wantEnabled: true,
			status:      autostart.Status{Platform: "darwin", Registered: true, Enabled: true, StartsAt: autostart.StartsAtLogin},
			wantSummary: autostart.SummaryLoginNotBoot,
		},
		{
			name:        "disable",
			body:        `{"enabled":false}`,
			wantEnabled: false,
			status:      autostart.Status{Platform: "linux"},
			wantSummary: autostart.SummaryOff,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotEnabled bool
			called := false
			rec := autostartPostRequest(t, func(_ context.Context, enabled bool) (autostart.Status, error) {
				called = true
				gotEnabled = enabled
				return tc.status, nil
			}, tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
			}
			if !called || gotEnabled != tc.wantEnabled {
				t.Fatalf("setter called=%v enabled=%v, want true %v", called, gotEnabled, tc.wantEnabled)
			}
			var resp autostartResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if !resp.Supported || resp.Summary != tc.wantSummary || resp.Status == nil {
				t.Errorf("resp = %+v, want supported summary=%q with status", resp, tc.wantSummary)
			}
		})
	}
}

func TestDaemonAutostartPostValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"invalid json", `{`},
		{"missing enabled", `{}`},
		{"null enabled", `{"enabled":null}`},
		{"non-bool enabled", `{"enabled":"yes"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			rec := autostartPostRequest(t, func(context.Context, bool) (autostart.Status, error) {
				called = true
				return autostart.Status{}, nil
			}, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
			if called {
				t.Error("setter ran on invalid request body")
			}
		})
	}
}

func TestDaemonAutostartPostError(t *testing.T) {
	rec := autostartPostRequest(t, func(context.Context, bool) (autostart.Status, error) {
		return autostart.Status{}, errors.New("could not enable lingering; run sudo loginctl enable-linger sahil")
	}, `{"enabled":true}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.Contains(body["error"], "sudo loginctl enable-linger sahil") {
		t.Errorf("error = %q", body["error"])
	}
}

func TestDaemonAutostartRejectsNonGetPostMethods(t *testing.T) {
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
		rec := autostartRequest(t, func(context.Context) (autostart.Status, error) {
			t.Errorf("%s reached GET probe", method)
			return autostart.Status{}, nil
		}, method)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s status = %d, want 405", method, rec.Code)
		}
	}
}
