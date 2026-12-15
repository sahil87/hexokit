package hosts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
	}

	results := CheckAll(t.Context(), nil, targets, 2)
	if len(results) != 3 {
		t.Fatalf("len(results) = %d, want 3", len(results))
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
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResponse(status int, body any) *http.Response {
	b, _ := json.Marshal(body)
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(string(b))),
	}
}

func TestCheckAll_NonLoopbackDriftComparesTargetURL(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusOK, map[string]any{
				"status":       "ok",
				"hostname":     "corp",
				"canonicalUrl": "https://hk-corp.tail1234.ts.net",
			}), nil
		}),
	}
	results := CheckAll(t.Context(), client, []CheckTarget{
		{
			Name:         "corp",
			URL:          "https://rk.company.com",
			CanonicalURL: "https://hk-corp.tail1234.ts.net", // already stored equal to reported canonicalUrl
			Transport:    TransportHTTPS,
		},
	}, 2)
	if len(results) != 1 || !results[0].Reachable || !results[0].Drift {
		t.Errorf("expected Drift=true when non-loopback url != canonicalUrl even if stored canonical_url matches: %+v", results)
	}
}

func TestCheckAndAutoSwitch(t *testing.T) {
	t.Run("probes canonicalUrl and updates hosts.yaml on 200 OK", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		if err := Save(hostsPath, File{
			Hosts: []Host{
				{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
				{Name: "corp", URL: "https://rk.company.com"},
			},
		}); err != nil {
			t.Fatal(err)
		}

		var canonicalProbed atomic.Bool
		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Host {
				case "loom2.tail1234.ts.net":
					return jsonResponse(http.StatusOK, map[string]any{
						"status":       "ok",
						"hostname":     "loom2",
						"version":      "v3.26.0",
						"canonicalUrl": "https://hk-loom2.tail1234.ts.net",
					}), nil
				case "hk-loom2.tail1234.ts.net":
					canonicalProbed.Store(true)
					return jsonResponse(http.StatusOK, map[string]any{
						"status":       "ok",
						"hostname":     "hk-loom2",
						"canonicalUrl": "https://hk-loom2.tail1234.ts.net",
					}), nil
				case "rk.company.com":
					return jsonResponse(http.StatusOK, map[string]any{
						"status":       "ok",
						"hostname":     "corp",
						"canonicalUrl": "https://hk-corp.tail1234.ts.net",
					}), nil
				default:
					return nil, errors.New("unexpected host: " + r.URL.Host)
				}
			}),
		}

		results := CheckAndAutoSwitch(t.Context(), client, hostsPath, []CheckTarget{
			{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net", Transport: TransportTailnet},
			{Name: "corp", URL: "https://rk.company.com", Transport: TransportHTTPS},
		}, 2)

		if !canonicalProbed.Load() {
			t.Fatal("expected reachability probe to https://hk-loom2.tail1234.ts.net/api/health")
		}
		if len(results) != 2 {
			t.Fatalf("len(results) = %d, want 2", len(results))
		}
		if !results[0].AutoSwitched || results[0].Drift || results[0].URL != "https://hk-loom2.tail1234.ts.net" || results[0].PreviousURL != "https://loom2.tail1234.ts.net" {
			t.Errorf("loom2 result = %+v", results[0])
		}
		// Custom domain never auto-switches; reports Drift=true.
		if results[1].AutoSwitched || !results[1].Drift || results[1].URL != "https://rk.company.com" {
			t.Errorf("corp result = %+v", results[1])
		}

		loaded, err := Load(hostsPath)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Hosts[0].URL != "https://hk-loom2.tail1234.ts.net" || loaded.Hosts[0].CanonicalURL != "https://hk-loom2.tail1234.ts.net" {
			t.Errorf("persisted loom2 = %+v", loaded.Hosts[0])
		}
		if loaded.Hosts[1].URL != "https://rk.company.com" {
			t.Errorf("persisted corp = %+v", loaded.Hosts[1])
		}
	})

	t.Run("probe failure leaves hosts.yaml untouched and keeps Drift=true", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		if err := Save(hostsPath, File{
			Hosts: []Host{
				{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
			},
		}); err != nil {
			t.Fatal(err)
		}

		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "loom2.tail1234.ts.net" {
					return jsonResponse(http.StatusOK, map[string]any{
						"status":       "ok",
						"hostname":     "loom2",
						"canonicalUrl": "https://hk-loom2.tail1234.ts.net",
					}), nil
				}
				return nil, errors.New("dial timeout")
			}),
		}

		results := CheckAndAutoSwitch(t.Context(), client, hostsPath, []CheckTarget{
			{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net", Transport: TransportTailnet},
		}, 2)

		if results[0].AutoSwitched || !results[0].Drift || results[0].URL != "https://loom2.tail1234.ts.net" {
			t.Errorf("result on probe failure = %+v", results[0])
		}
		loaded, err := Load(hostsPath)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Hosts[0].URL != "https://loom2.tail1234.ts.net" {
			t.Errorf("hosts.yaml modified on failed probe: %+v", loaded.Hosts[0])
		}
	})

	t.Run("collision blocks auto-switch without corrupting hosts.yaml", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		if err := Save(hostsPath, File{
			Hosts: []Host{
				{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
				{Name: "existing", URL: "https://hk-loom2.tail1234.ts.net", CanonicalURL: "https://hk-loom2.tail1234.ts.net"},
			},
		}); err != nil {
			t.Fatal(err)
		}

		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return jsonResponse(http.StatusOK, map[string]any{
					"status":       "ok",
					"hostname":     "loom2",
					"canonicalUrl": "https://hk-loom2.tail1234.ts.net",
				}), nil
			}),
		}

		results := CheckAndAutoSwitch(t.Context(), client, hostsPath, []CheckTarget{
			{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net", Transport: TransportTailnet},
		}, 2)

		if results[0].AutoSwitched || !results[0].Drift || results[0].URL != "https://loom2.tail1234.ts.net" {
			t.Errorf("result on collision = %+v", results[0])
		}
	})

	t.Run("refreshes cached peer name when derived name changes without collision", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		if err := Save(hostsPath, File{
			Hosts: []Host{
				{Name: "alpha", URL: "https://alpha.tail1234.ts.net", CanonicalURL: "https://alpha.tail1234.ts.net"},
				{Name: "old-name", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
			},
		}); err != nil {
			t.Fatal(err)
		}

		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "alpha.tail1234.ts.net" {
					return jsonResponse(http.StatusOK, map[string]any{
						"status":       "ok",
						"hostname":     "alpha",
						"canonicalUrl": "https://alpha.tail1234.ts.net",
					}), nil
				}
				return jsonResponse(http.StatusOK, map[string]any{
					"status":       "ok",
					"hostname":     "loom2.local",
					"instanceName": "New Name",
					"canonicalUrl": "https://loom2.tail1234.ts.net",
				}), nil
			}),
		}

		results := CheckAndAutoSwitch(t.Context(), client, hostsPath, []CheckTarget{
			{Name: "alpha", URL: "https://alpha.tail1234.ts.net", CanonicalURL: "https://alpha.tail1234.ts.net", Transport: TransportTailnet},
			{Name: "old-name", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net", Transport: TransportTailnet},
		}, 2)

		if len(results) != 2 || results[1].Name != "new-name" {
			t.Fatalf("results = %+v, want results[1].Name == new-name", results)
		}
		loaded, err := Load(hostsPath)
		if err != nil {
			t.Fatal(err)
		}
		if len(loaded.Hosts) != 2 || loaded.Hosts[0].Name != "alpha" || loaded.Hosts[1].Name != "new-name" || loaded.Hosts[1].URL != "https://loom2.tail1234.ts.net" {
			t.Errorf("hosts.yaml = %+v, want alpha then new-name preserving URL and order", loaded.Hosts)
		}
	})

	t.Run("skips cached peer name refresh on collision", func(t *testing.T) {
		hostsPath := filepath.Join(t.TempDir(), FileName)
		if err := Save(hostsPath, File{
			Hosts: []Host{
				{Name: "new-name", URL: "https://existing.tail1234.ts.net", CanonicalURL: "https://existing.tail1234.ts.net"},
				{Name: "old-name", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
			},
		}); err != nil {
			t.Fatal(err)
		}

		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "existing.tail1234.ts.net" {
					return jsonResponse(http.StatusOK, map[string]any{
						"status":       "ok",
						"hostname":     "new-name",
						"canonicalUrl": "https://existing.tail1234.ts.net",
					}), nil
				}
				return jsonResponse(http.StatusOK, map[string]any{
					"status":       "ok",
					"hostname":     "loom2",
					"instanceName": "new-name",
					"canonicalUrl": "https://loom2.tail1234.ts.net",
				}), nil
			}),
		}

		results := CheckAndAutoSwitch(t.Context(), client, hostsPath, []CheckTarget{
			{Name: "new-name", URL: "https://existing.tail1234.ts.net", CanonicalURL: "https://existing.tail1234.ts.net", Transport: TransportTailnet},
			{Name: "old-name", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net", Transport: TransportTailnet},
		}, 2)

		if len(results) != 2 || results[1].Name != "old-name" {
			t.Fatalf("results = %+v, want results[1].Name == old-name on collision", results)
		}
		loaded, err := Load(hostsPath)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Hosts[0].Name != "new-name" || loaded.Hosts[1].Name != "old-name" {
			t.Errorf("hosts.yaml mutated on name collision: %+v", loaded.Hosts)
		}
	})
}
