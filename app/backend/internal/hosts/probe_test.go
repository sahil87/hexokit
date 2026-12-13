package hosts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProbe_SuccessAndNormalization(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "loom2.local",
			"instanceName": "Loom 2",
			"canonicalUrl": "HTTPS://HK-LOOM2.tail1234.ts.net:443/extra",
			"version":      "v3.25.0",
			"os":           "linux",
			"tunnel":       6123,
		})
	}))
	defer srv.Close()

	info, _, err := Probe(t.Context(), srv.Client(), srv.URL+"/ignored/path")
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if info.Status != "ok" || info.InstanceName != "Loom 2" || info.Version != "v3.25.0" {
		t.Errorf("Probe() info = %+v", info)
	}
	if info.CanonicalURL != "https://hk-loom2.tail1234.ts.net" {
		t.Errorf("Probe() CanonicalURL = %q, want normalized origin", info.CanonicalURL)
	}
}

func TestProbe_DropsInvalidCanonicalURLAndRefusesRedirectsAndBadResponses(t *testing.T) {
	t.Run("drops invalid canonicalUrl", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":       "ok",
				"hostname":     "loom2",
				"canonicalUrl": "https://user:pass@evil.ts.net",
			})
		}))
		defer srv.Close()

		info, _, err := Probe(t.Context(), srv.Client(), srv.URL)
		if err != nil {
			t.Fatalf("Probe() error = %v", err)
		}
		if info.CanonicalURL != "" {
			t.Errorf("CanonicalURL = %q, want cleared invalid value", info.CanonicalURL)
		}
	})

	t.Run("refuses redirects", func(t *testing.T) {
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"status":"ok","hostname":"target"}`))
		}))
		defer target.Close()

		redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+"/api/health", http.StatusFound)
		}))
		defer redir.Close()

		if _, _, err := Probe(t.Context(), redir.Client(), redir.URL); err == nil {
			t.Error("Probe() followed redirect, want error")
		}
	})

	t.Run("rejects non-ok status and non-200 HTTP", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"status":"degraded"}`))
		}))
		defer srv.Close()
		if _, _, err := Probe(t.Context(), srv.Client(), srv.URL); err == nil {
			t.Error("Probe(degraded) = nil error, want error")
		}

		srv503 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv503.Close()
		if _, _, err := Probe(t.Context(), srv503.Client(), srv503.URL); err == nil {
			t.Error("Probe(503) = nil error, want error")
		}
	})

	t.Run("enforces 64 KiB body cap", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"status":"ok","hostname":"` + strings.Repeat("a", maxProbeBodyBytes+100) + `"}`))
		}))
		defer srv.Close()
		if _, _, err := Probe(t.Context(), srv.Client(), srv.URL); err == nil || !strings.Contains(err.Error(), "exceeded") {
			t.Errorf("Probe(oversized) error = %v, want size-cap error", err)
		}
	})

	t.Run("respects caller context cancellation", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		defer srv.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if _, _, err := Probe(ctx, srv.Client(), srv.URL); err == nil {
			t.Error("Probe(canceled) = nil error, want timeout error")
		}
	})
}

func TestCheckAll_OrderConcurrencyAndDrift(t *testing.T) {
	if got := CheckAll(t.Context(), nil, nil, 0); len(got) != 0 || got == nil {
		t.Fatalf("CheckAll(empty) = %#v, want non-nil empty slice", got)
	}

	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	trackConcurrency := func() func() {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		return func() { inFlight.Add(-1) }
	}

	driftSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer trackConcurrency()()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "a",
			"version":      "v3.25.0",
			"canonicalUrl": "https://hk-a-new.ts.net",
		})
	}))
	defer driftSrv.Close()

	matchSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer trackConcurrency()()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "c",
			"version":      "v3.25.0",
			"canonicalUrl": "https://hk-c.ts.net",
		})
	}))
	defer matchSrv.Close()

	deadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := deadSrv.URL
	deadSrv.Close()

	targets := []CheckTarget{
		{Name: "a", URL: driftSrv.URL, CanonicalURL: "https://hk-a.ts.net"},
		{Name: "b", URL: deadURL},
		{Name: "c", URL: matchSrv.URL, CanonicalURL: "https://hk-c.ts.net"},
		{Name: "d", URL: driftSrv.URL, Transport: TransportSSH},
	}

	results := CheckAll(t.Context(), nil, targets, 2)
	if len(results) != 4 {
		t.Fatalf("len(results) = %d, want 4", len(results))
	}
	if maxInFlight.Load() > 2 {
		t.Errorf("max concurrency = %d, want <= 2", maxInFlight.Load())
	}

	// Order preserved & drift detected on a.
	if results[0].Name != "a" || !results[0].Reachable || !results[0].Drift || results[0].Version != "v3.25.0" {
		t.Errorf("result[0] = %+v", results[0])
	}
	// Dead host fails cleanly.
	if results[1].Name != "b" || results[1].Reachable || results[1].Error == "" {
		t.Errorf("result[1] = %+v", results[1])
	}
	// Matching canonicalUrl has Drift=false.
	if results[2].Name != "c" || !results[2].Reachable || results[2].Drift {
		t.Errorf("result[2] = %+v", results[2])
	}
	// SSH tunnel target ignores canonicalUrl drift.
	if results[3].Name != "d" || !results[3].Reachable || results[3].Drift || results[3].Transport != TransportSSH {
		t.Errorf("result[3] = %+v", results[3])
	}
}
