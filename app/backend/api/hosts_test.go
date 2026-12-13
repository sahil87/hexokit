package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rk/internal/hosts"
	"rk/internal/remote"
	"rk/internal/settings"
	"rk/internal/tailnet"
)

func newTestHostsServer(t *testing.T) (http.Handler, *Server, string, string) {
	t.Helper()
	isolateSettings(t)
	dir := t.TempDir()
	hostsPath := filepath.Join(dir, "hosts.yaml")
	remotesPath := filepath.Join(dir, "remotes.yaml")

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	_, s := NewTestRouterAndServer(logger, nil, nil, "loom1")
	s.hostsPathFn = func() (string, error) { return hostsPath, nil }
	s.remotesPathFn = func() (string, error) { return remotesPath, nil }
	s.SetVersion("v3.25.0", "boot-1", false, 1000, 6123)
	return s.buildRouter(), s, hostsPath, remotesPath
}

func doJSONPost(router http.Handler, path string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestHostsListEndpoint(t *testing.T) {
	_, s, hostsPath, remotesPath := newTestHostsServer(t)
	name := "Loom 1"
	if err := settings.SetInstanceName(&name); err != nil {
		t.Fatal(err)
	}
	s.SetTailnet(&mockTailnetController{
		status: tailnet.Status{
			State:        tailnet.StateReady,
			Enabled:      true,
			CanonicalURL: "https://hk-loom1.tail1234.ts.net",
		},
	})
	router := s.buildRouter()

	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{
			{Name: "loom2", URL: "https://hk-loom2.tail1234.ts.net", CanonicalURL: "https://hk-loom2.tail1234.ts.net"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := remote.Save(remotesPath, remote.File{
		Remotes: []remote.Remote{
			{Name: "buildbox", Target: "sahil@buildbox", LocalPort: 3100},
		},
	}); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/hosts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var got hostsListResponse
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Self.Hostname != "loom1" || got.Self.InstanceName != "Loom 1" ||
		got.Self.CanonicalURL != "https://hk-loom1.tail1234.ts.net" ||
		got.Self.Version != "v3.25.0" || got.Self.OS != runtime.GOOS {
		t.Errorf("self = %+v", got.Self)
	}
	if len(got.Hosts) != 2 {
		t.Fatalf("hosts len = %d, want 2: %+v", len(got.Hosts), got.Hosts)
	}
	if got.Hosts[0].Name != "loom2" || got.Hosts[0].Transport != hosts.TransportTailnet || got.Hosts[0].Source != "hosts" || got.Hosts[0].ReadOnly {
		t.Errorf("hosts[0] = %+v", got.Hosts[0])
	}
	if got.Hosts[1].Name != "buildbox" || got.Hosts[1].Transport != hosts.TransportSSH || got.Hosts[1].Source != "remotes" || !got.Hosts[1].ReadOnly || got.Hosts[1].Target != "sahil@buildbox" {
		t.Errorf("hosts[1] = %+v", got.Hosts[1])
	}
}

func TestHostsListEndpoint_EmptyAndCorruptRemotesDegradesGracefully(t *testing.T) {
	router, _, hostsPath, remotesPath := newTestHostsServer(t)

	// Empty stores yield non-null [] array.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/hosts", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"hosts":[]`)) {
		t.Fatalf("empty GET /api/hosts = %d %s, want []", rec.Code, rec.Body.String())
	}

	// Corrupt remotes.yaml logs warning and still returns hosts.yaml.
	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{{Name: "loom2", URL: "https://hk-loom2.tail1234.ts.net"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(remotesPath, []byte(":\n\tbad"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/hosts", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("status with corrupt remotes = %d, want 200", rec2.Code)
	}
	var got hostsListResponse
	if err := json.NewDecoder(rec2.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Hosts) != 1 || got.Hosts[0].Name != "loom2" {
		t.Errorf("hosts = %+v, want [loom2]", got.Hosts)
	}
}

func TestHostsAddEndpoint(t *testing.T) {
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "loom2.tail1234.ts.net",
			"instanceName": "Loom 2",
			"canonicalUrl": "https://hk-loom2.tail1234.ts.net",
			"version":      "v3.25.0",
		})
	}))
	defer peer.Close()

	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	t.Run("probed add and idempotent re-add", func(t *testing.T) {
		router, _, hostsPath, _ := newTestHostsServer(t)

		rec := doJSONPost(router, "/api/hosts/add", `{"url":"`+peer.URL+`/extra"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("add status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var resp hostsAddResponse
		if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
			t.Fatal(err)
		}
		if !resp.Probed || resp.Existing || resp.Host.Name != "loom-2" || resp.Host.CanonicalURL != "https://hk-loom2.tail1234.ts.net" {
			t.Errorf("add resp = %+v", resp)
		}

		// Idempotent re-add with matching URL.
		rec2 := doJSONPost(router, "/api/hosts/add", `{"url":"`+peer.URL+`"}`)
		if rec2.Code != http.StatusOK {
			t.Fatalf("re-add status = %d, body = %s", rec2.Code, rec2.Body.String())
		}
		var resp2 hostsAddResponse
		if err := json.NewDecoder(rec2.Body).Decode(&resp2); err != nil {
			t.Fatal(err)
		}
		if !resp2.Existing || resp2.Host.Name != "loom-2" {
			t.Errorf("re-add resp = %+v, want existing=true", resp2)
		}

		// Conflicting rename of existing URL -> 409.
		recConflict := doJSONPost(router, "/api/hosts/add", `{"url":"`+peer.URL+`","name":"other"}`)
		if recConflict.Code != http.StatusConflict {
			t.Errorf("rename conflict status = %d, want 409", recConflict.Code)
		}

		// Name collision with different URL -> 409.
		recNameDup := doJSONPost(router, "/api/hosts/add", `{"url":"https://other.ts.net","name":"loom-2","noProbe":true}`)
		if recNameDup.Code != http.StatusConflict {
			t.Errorf("name collision status = %d, want 409", recNameDup.Code)
		}

		loaded, err := hosts.Load(hostsPath)
		if err != nil || len(loaded.Hosts) != 1 {
			t.Errorf("persisted hosts = %+v, err=%v", loaded.Hosts, err)
		}
	})

	t.Run("validation, offline, noProbe, and self-dedupe", func(t *testing.T) {
		_, s, hostsPath, _ := newTestHostsServer(t)
		s.SetTailnet(&mockTailnetController{
			status: tailnet.Status{
				State:        tailnet.StateReady,
				Enabled:      true,
				CanonicalURL: "https://hk-loom1.tail1234.ts.net",
			},
		})
		s.listenPort = 6123
		router := s.buildRouter()

		for _, tc := range []struct {
			name string
			body string
			want int
		}{
			{"malformed json", "{", http.StatusBadRequest},
			{"invalid url", `{"url":"ssh://box"}`, http.StatusBadRequest},
			{"invalid name", `{"url":"https://box.ts.net","name":"-bad","noProbe":true}`, http.StatusBadRequest},
			{"noProbe without name", `{"url":"https://box.ts.net","noProbe":true}`, http.StatusBadRequest},
			{"offline without name", `{"url":"` + deadURL + `"}`, http.StatusBadGateway},
			{"self by canonical", `{"url":"https://hk-loom1.tail1234.ts.net","name":"self","noProbe":true}`, http.StatusConflict},
			{"self by loopback", `{"url":"http://127.0.0.1:6123","name":"self","noProbe":true}`, http.StatusConflict},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec := doJSONPost(router, "/api/hosts/add", tc.body)
				if rec.Code != tc.want {
					t.Errorf("%s: status = %d, want %d (body: %s)", tc.name, rec.Code, tc.want, rec.Body.String())
				}
			})
		}

		// Offline with explicit name succeeds with warning.
		rec := doJSONPost(router, "/api/hosts/add", `{"url":"`+deadURL+`","name":"offline-box"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("offline with name status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var resp hostsAddResponse
		if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
			t.Fatal(err)
		}
		if resp.Probed || resp.Warning == "" || resp.Host.Name != "offline-box" {
			t.Errorf("offline resp = %+v", resp)
		}

		loaded, err := hosts.Load(hostsPath)
		if err != nil || len(loaded.Hosts) != 1 || loaded.Hosts[0].Name != "offline-box" {
			t.Errorf("persisted hosts = %+v, err=%v", loaded.Hosts, err)
		}
	})
}

func TestHostsRemoveEndpoint(t *testing.T) {
	router, _, hostsPath, remotesPath := newTestHostsServer(t)
	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{{Name: "loom2", URL: "https://hk-loom2.tail1234.ts.net"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := remote.Save(remotesPath, remote.File{
		Remotes: []remote.Remote{{Name: "buildbox", Target: "sahil@buildbox", LocalPort: 3100}},
	}); err != nil {
		t.Fatal(err)
	}

	if rec := doJSONPost(router, "/api/hosts/remove", "{"); rec.Code != http.StatusBadRequest {
		t.Errorf("malformed status = %d, want 400", rec.Code)
	}
	if rec := doJSONPost(router, "/api/hosts/remove", `{"name":"-bad"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid name status = %d, want 400", rec.Code)
	}
	if rec := doJSONPost(router, "/api/hosts/remove", `{"name":"buildbox"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "rk remote remove buildbox") {
		t.Errorf("ssh remote status = %d, body = %s, want 409 with rk remote remove hint", rec.Code, rec.Body.String())
	}
	if rec := doJSONPost(router, "/api/hosts/remove", `{"name":"ghost"}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown status = %d, want 404", rec.Code)
	}

	rec := doJSONPost(router, "/api/hosts/remove", `{"name":"loom2"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("remove status = %d, body = %s", rec.Code, rec.Body.String())
	}
	loaded, err := hosts.Load(hostsPath)
	if err != nil || len(loaded.Hosts) != 0 {
		t.Errorf("hosts after remove = %+v, err=%v", loaded.Hosts, err)
	}
}

func TestHostsCheckEndpoint(t *testing.T) {
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "loom2",
			"version":      "v3.25.0",
			"canonicalUrl": "https://hk-loom2-new.tail1234.ts.net",
		})
	}))
	defer peer.Close()

	router, _, hostsPath, _ := newTestHostsServer(t)
	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{
			{Name: "loom2", URL: peer.URL, CanonicalURL: "https://hk-loom2.tail1234.ts.net"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Empty body checks all hosts.
	rec := doJSONPost(router, "/api/hosts/check", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("check all status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Results []hosts.CheckResult `json:"results"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Results) != 1 || !got.Results[0].Reachable || !got.Results[0].Drift || got.Results[0].Version != "v3.25.0" {
		t.Errorf("check all results = %+v", got.Results)
	}

	// Unknown named host -> 404.
	if rec404 := doJSONPost(router, "/api/hosts/check", `{"name":"ghost"}`); rec404.Code != http.StatusNotFound {
		t.Errorf("unknown name status = %d, want 404", rec404.Code)
	}
	// Malformed JSON -> 400.
	if rec400 := doJSONPost(router, "/api/hosts/check", "{"); rec400.Code != http.StatusBadRequest {
		t.Errorf("malformed status = %d, want 400", rec400.Code)
	}
}
