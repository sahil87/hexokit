package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

type apiRoundTripFunc func(*http.Request) (*http.Response, error)

func (f apiRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHostsCheckEndpoint_AutoSwitch(t *testing.T) {
	_, s, hostsPath, _ := newTestHostsServer(t)
	s.hostsHTTPClient = &http.Client{
		Transport: apiRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			var body string
			switch r.URL.Host {
			case "loom2.tail1234.ts.net":
				body = `{"status":"ok","hostname":"loom2","version":"v3.26.0","canonicalUrl":"https://hk-loom2.tail1234.ts.net"}`
			case "hk-loom2.tail1234.ts.net":
				body = `{"status":"ok","hostname":"hk-loom2","version":"v3.26.0","canonicalUrl":"https://hk-loom2.tail1234.ts.net"}`
			default:
				return nil, fmt.Errorf("unexpected host %s", r.URL.Host)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		}),
	}
	router := s.buildRouter()

	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{
			{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	rec := doJSONPost(router, "/api/hosts/check", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Results []hosts.CheckResult `json:"results"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Results) != 1 || !got.Results[0].AutoSwitched || got.Results[0].Drift ||
		got.Results[0].URL != "https://hk-loom2.tail1234.ts.net" ||
		got.Results[0].PreviousURL != "https://loom2.tail1234.ts.net" {
		t.Errorf("check auto-switch results = %+v", got.Results)
	}
	loaded, err := hosts.Load(hostsPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Hosts[0].URL != "https://hk-loom2.tail1234.ts.net" {
		t.Errorf("persisted URL = %q", loaded.Hosts[0].URL)
	}
}

func TestHostsUpdateURLEndpoint(t *testing.T) {
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "corp",
			"canonicalUrl": "https://hk-corp.tail1234.ts.net",
		})
	}))
	defer peer.Close()

	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	_, s, hostsPath, remotesPath := newTestHostsServer(t)
	s.SetTailnet(&mockTailnetController{
		status: tailnet.Status{
			State:        tailnet.StateReady,
			Enabled:      true,
			CanonicalURL: "https://hk-self.tail1234.ts.net",
		},
	})
	s.listenPort = 6123
	router := s.buildRouter()

	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{
			{Name: "corp", URL: "https://rk.company.com"},
			{Name: "other", URL: "https://other.tail1234.ts.net"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := remote.Save(remotesPath, remote.File{
		Remotes: []remote.Remote{{Name: "buildbox", Target: "sahil@buildbox", LocalPort: 3100}},
	}); err != nil {
		t.Fatal(err)
	}

	// 400 invalid inputs.
	for _, body := range []string{"{", `{"name":"-bad","url":"https://a.ts.net"}`, `{"name":"corp","url":"ssh://bad"}`} {
		if rec := doJSONPost(router, "/api/hosts/update-url", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s -> %d, want 400", body, rec.Code)
		}
	}
	// 404 unknown host.
	if rec := doJSONPost(router, "/api/hosts/update-url", `{"name":"ghost","url":"`+peer.URL+`"}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown -> %d, want 404", rec.Code)
	}
	// 409 SSH remote.
	if rec := doJSONPost(router, "/api/hosts/update-url", `{"name":"buildbox","url":"`+peer.URL+`"}`); rec.Code != http.StatusConflict {
		t.Errorf("ssh remote -> %d, want 409", rec.Code)
	}
	// 502 unreachable target without mutating disk.
	if rec := doJSONPost(router, "/api/hosts/update-url", `{"name":"corp","url":"`+deadURL+`"}`); rec.Code != http.StatusBadGateway {
		t.Errorf("unreachable -> %d, want 502", rec.Code)
	}
	// 409 self target.
	selfPeer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "self",
			"canonicalUrl": "https://hk-self.tail1234.ts.net",
		})
	}))
	defer selfPeer.Close()
	if rec := doJSONPost(router, "/api/hosts/update-url", `{"name":"corp","url":"`+selfPeer.URL+`"}`); rec.Code != http.StatusConflict {
		t.Errorf("self -> %d, want 409", rec.Code)
	}
	// 409 collision with another entry.
	otherPeer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "hostname": "other"})
	}))
	defer otherPeer.Close()
	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{
			{Name: "corp", URL: "https://rk.company.com"},
			{Name: "other", URL: otherPeer.URL},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if rec := doJSONPost(router, "/api/hosts/update-url", `{"name":"corp","url":"`+otherPeer.URL+`"}`); rec.Code != http.StatusConflict {
		t.Errorf("collision -> %d, want 409", rec.Code)
	}

	// 200 OK updates url and canonical_url in place.
	rec := doJSONPost(router, "/api/hosts/update-url", `{"name":"corp","url":"`+peer.URL+`/extra"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid update -> %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Host hostListEntry `json:"host"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Host.Name != "corp" || resp.Host.URL != peer.URL || resp.Host.CanonicalURL != "https://hk-corp.tail1234.ts.net" {
		t.Errorf("updated host = %+v", resp.Host)
	}
	loaded, err := hosts.Load(hostsPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Hosts[0].Name != "corp" || loaded.Hosts[0].URL != peer.URL || loaded.Hosts[0].CanonicalURL != "https://hk-corp.tail1234.ts.net" || loaded.Hosts[1].Name != "other" {
		t.Errorf("persisted hosts = %+v", loaded.Hosts)
	}
}

func TestHostsConnectSSHEndpoint_SecurityAndValidationGates(t *testing.T) {
	_, s, _, _ := newTestHostsServer(t)
	called := false
	s.hostsConnectSSHFn = func(context.Context, string, bool, func(string)) (hostsConnectSSHDone, error) {
		called = true
		return hostsConnectSSHDone{}, nil
	}
	router := s.buildRouter()

	doReq := func(remoteAddr, xff, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/hosts/connect-ssh", strings.NewReader(body))
		req.RemoteAddr = remoteAddr
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	for _, tc := range []struct {
		name       string
		remoteAddr string
		xff        string
		body       string
		want       int
	}{
		{"remote IPv4 rejected", "100.64.0.9:51234", "", `{"target":"user@box"}`, http.StatusForbidden},
		{"X-Forwarded-For rejected", "127.0.0.1:51234", "100.64.0.9", `{"target":"user@box"}`, http.StatusForbidden},
		{"malformed JSON rejected", "127.0.0.1:51234", "", `{`, http.StatusBadRequest},
		{"empty target rejected", "127.0.0.1:51234", "", `{"target":"   "}`, http.StatusBadRequest},
		{"hostile flag target rejected", "127.0.0.1:51234", "", `{"target":"-oProxyCommand=id"}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			rec := doReq(tc.remoteAddr, tc.xff, tc.body)
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d (body: %s)", rec.Code, tc.want, rec.Body.String())
			}
			if called {
				t.Error("hostsConnectSSHFn must not be called when gate rejects")
			}
		})
	}

	// Windows OS rejected with 400 before invoking runner.
	origOS := hostsConnectGOOS
	hostsConnectGOOS = "windows"
	t.Cleanup(func() { hostsConnectGOOS = origOS })
	called = false
	recWin := doReq("[::1]:51234", "", `{"target":"user@box"}`)
	if recWin.Code != http.StatusBadRequest || called {
		t.Errorf("windows gate = %d called=%v, want 400 false", recWin.Code, called)
	}
}

func TestHostsConnectSSHEndpoint_StreamsNDJSONProgressAndDone(t *testing.T) {
	_, s, _, _ := newTestHostsServer(t)
	s.hostsConnectSSHFn = func(_ context.Context, target string, tailscale bool, emit func(string)) (hostsConnectSSHDone, error) {
		if target != "user@box" || !tailscale {
			return hostsConnectSSHDone{}, fmt.Errorf("unexpected args (%q, %v)", target, tailscale)
		}
		emit("connecting to box…")
		emit("Sign in to Tailscale:")
		emit("https://login.tailscale.com/a/123456")
		return hostsConnectSSHDone{
			Origin:    "https://hk-box.tail1234.ts.net",
			Name:      "box",
			Transport: hosts.TransportTailnet,
		}, nil
	}
	router := s.buildRouter()

	req := httptest.NewRequest(http.MethodPost, "/api/hosts/connect-ssh", strings.NewReader(`{"target":"user@box","tailscale":true}`))
	req.RemoteAddr = "127.0.0.1:55555"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/x-ndjson" {
		t.Errorf("Content-Type = %q, want application/x-ndjson", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache", cc)
	}

	var frames []hostsConnectSSHFrame
	scanner := bufio.NewScanner(rec.Body)
	for scanner.Scan() {
		var f hostsConnectSSHFrame
		if err := json.Unmarshal(scanner.Bytes(), &f); err != nil {
			t.Fatalf("decode frame %q: %v", scanner.Text(), err)
		}
		frames = append(frames, f)
	}
	if len(frames) != 4 {
		t.Fatalf("frames len = %d, want 4: %+v", len(frames), frames)
	}
	if frames[0].Type != "progress" || frames[0].Line != "connecting to box…" {
		t.Errorf("frames[0] = %+v", frames[0])
	}
	if frames[2].Type != "progress" || frames[2].Line != "https://login.tailscale.com/a/123456" {
		t.Errorf("frames[2] = %+v", frames[2])
	}
	if frames[3].Type != "done" || frames[3].Origin != "https://hk-box.tail1234.ts.net" || frames[3].Name != "box" || frames[3].Transport != hosts.TransportTailnet {
		t.Errorf("frames[3] = %+v", frames[3])
	}
}

func TestHostsConnectSSHEndpoint_StreamsErrorFrame(t *testing.T) {
	_, s, _, _ := newTestHostsServer(t)
	s.hostsConnectSSHFn = func(context.Context, string, bool, func(string)) (hostsConnectSSHDone, error) {
		return hostsConnectSSHDone{}, errors.New("ssh to user@box failed non-interactively")
	}
	router := s.buildRouter()

	req := httptest.NewRequest(http.MethodPost, "/api/hosts/connect-ssh", strings.NewReader(`{"target":"user@box"}`))
	req.RemoteAddr = "[::1]:55555"
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 streaming frame", rec.Code)
	}
	var frame hostsConnectSSHFrame
	if err := json.Unmarshal(bytes.TrimSpace(rec.Body.Bytes()), &frame); err != nil {
		t.Fatalf("decode error frame: %v", err)
	}
	if frame.Type != "error" || !strings.Contains(frame.Error, "failed non-interactively") {
		t.Errorf("frame = %+v", frame)
	}
}

func TestRunHostsConnectSSH_SubprocessSeam(t *testing.T) {
	name, local := parseRemoteAddOutput("Name:   buildbox\nTarget: user@buildbox\nLocal:  http://127.0.0.1:3102\n")
	if name != "buildbox" || local != "http://127.0.0.1:3102" {
		t.Errorf("parseRemoteAddOutput = (%q, %q)", name, local)
	}

	tmp := t.TempDir()
	fakeRK := filepath.Join(tmp, "rk")
	script := `#!/bin/sh
if [ "$1" = "remote" ] && [ "$2" = "add" ]; then
  echo "Name:   box"
  echo "Target: $3"
  echo "Local:  http://127.0.0.1:3100"
  exit 0
fi
if [ "$1" = "remote" ] && [ "$2" = "connect" ] && [ "$4" = "--tailscale" ]; then
  echo "connecting to fresh…" >&2
  echo "Sign in at https://login.tailscale.com/a/xyz" >&2
  echo "https://hk-fresh.tail1234.ts.net"
  exit 0
fi
if [ "$1" = "remote" ] && [ "$2" = "connect" ]; then
  echo "connecting to $3…" >&2
  echo "http://127.0.0.1:3100"
  exit 0
fi
exit 2
`
	if err := os.WriteFile(fakeRK, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	origSelf := resolveSelfPathFn
	resolveSelfPathFn = func() (string, error) { return fakeRK, nil }
	t.Cleanup(func() { resolveSelfPathFn = origSelf })

	_, s, hostsPath, _ := newTestHostsServer(t)
	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{{Name: "fresh-box", URL: "https://hk-fresh.tail1234.ts.net"}},
	}); err != nil {
		t.Fatal(err)
	}

	// Non-tailscale tunnel flow: remote add + remote connect <name>.
	var lines []string
	done, err := s.runHostsConnectSSH(context.Background(), "user@box", false, func(l string) {
		lines = append(lines, l)
	})
	if err != nil {
		t.Fatalf("tunnel runHostsConnectSSH error = %v", err)
	}
	if done.Origin != "http://127.0.0.1:3100" || done.Name != "box" || done.Transport != hosts.TransportSSH {
		t.Errorf("tunnel done = %+v", done)
	}
	if len(lines) != 1 || lines[0] != "connecting to box…" {
		t.Errorf("tunnel lines = %v", lines)
	}

	// Tailscale flow: remote connect <target> --tailscale.
	var tsLines []string
	tsDone, err := s.runHostsConnectSSH(context.Background(), "user@fresh", true, func(l string) {
		tsLines = append(tsLines, l)
	})
	if err != nil {
		t.Fatalf("tailscale runHostsConnectSSH error = %v", err)
	}
	if tsDone.Origin != "https://hk-fresh.tail1234.ts.net" || tsDone.Name != "fresh-box" || tsDone.Transport != hosts.TransportTailnet {
		t.Errorf("tailscale done = %+v", tsDone)
	}
	if len(tsLines) != 2 || tsLines[1] != "Sign in at https://login.tailscale.com/a/xyz" {
		t.Errorf("tailscale lines = %v", tsLines)
	}
}
