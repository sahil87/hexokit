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
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"hexokit/internal/hosts"
	"hexokit/internal/settings"
	"hexokit/internal/tailnet"
)

func newTestHostsServer(t *testing.T) (http.Handler, *Server, string) {
	t.Helper()
	isolateSettings(t)
	dir := t.TempDir()
	hostsPath := filepath.Join(dir, "hosts.yaml")

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	_, s := NewTestRouterAndServer(logger, nil, nil, "loom1")
	s.hostsPathFn = func() (string, error) { return hostsPath, nil }
	s.SetVersion("v3.25.0", "boot-1", false, 1000, 6123)
	return s.buildRouter(), s, hostsPath
}

func doJSONPost(router http.Handler, path string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestHostsListEndpoint(t *testing.T) {
	_, s, hostsPath := newTestHostsServer(t)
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
	if len(got.Hosts) != 1 {
		t.Fatalf("hosts len = %d, want 1: %+v", len(got.Hosts), got.Hosts)
	}
	if got.Hosts[0].Name != "loom2" || got.Hosts[0].Transport != hosts.TransportTailnet {
		t.Errorf("hosts[0] = %+v", got.Hosts[0])
	}
}

func TestHostsListEndpoint_EmptyReturnsNonNullArray(t *testing.T) {
	router, _, _ := newTestHostsServer(t)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/hosts", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"hosts":[]`)) {
		t.Fatalf("empty GET /api/hosts = %d %s, want []", rec.Code, rec.Body.String())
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
		router, _, hostsPath := newTestHostsServer(t)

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
		_, s, hostsPath := newTestHostsServer(t)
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
	router, _, hostsPath := newTestHostsServer(t)
	if err := hosts.Save(hostsPath, hosts.File{
		Hosts: []hosts.Host{{Name: "loom2", URL: "https://hk-loom2.tail1234.ts.net"}},
	}); err != nil {
		t.Fatal(err)
	}

	if rec := doJSONPost(router, "/api/hosts/remove", "{"); rec.Code != http.StatusBadRequest {
		t.Errorf("malformed status = %d, want 400", rec.Code)
	}
	if rec := doJSONPost(router, "/api/hosts/remove", `{"name":"-bad"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid name status = %d, want 400", rec.Code)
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

	router, _, hostsPath := newTestHostsServer(t)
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
	_, s, hostsPath := newTestHostsServer(t)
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

	_, s, hostsPath := newTestHostsServer(t)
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
	_, s, _ := newTestHostsServer(t)
	called := false
	s.hostsConnectSSHFn = func(context.Context, string, func(string)) (hostsConnectSSHDone, error) {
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
	_, s, _ := newTestHostsServer(t)
	s.initSSEHub()
	conn := newTestStateConn(s.sseHub, "ssh-hosts-c", 16)
	s.sseHub.replayGlobalSlots(conn)
	t.Cleanup(func() { s.sseHub.dropStateConn(conn) })
	_ = drainFrames(conn.ch)

	s.hostsConnectSSHFn = func(_ context.Context, target string, emit func(string)) (hostsConnectSSHDone, error) {
		if target != "user@box" {
			return hostsConnectSSHDone{}, fmt.Errorf("unexpected target %q", target)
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

	req := httptest.NewRequest(http.MethodPost, "/api/hosts/connect-ssh", strings.NewReader(`{"target":"user@box"}`))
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

	sawHosts := false
	for _, f := range decodeEnvelopes(drainFrames(conn.ch)) {
		if rawStr(f, "type") == "hosts" {
			sawHosts = true
		}
	}
	if !sawHosts {
		t.Error("expected event: hosts after SSH bootstrap completion")
	}
}

func TestHostsConnectSSHEndpoint_StreamsErrorFrame(t *testing.T) {
	_, s, _ := newTestHostsServer(t)
	s.hostsConnectSSHFn = func(context.Context, string, func(string)) (hostsConnectSSHDone, error) {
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
	tmp := t.TempDir()
	fakeRK := filepath.Join(tmp, "rk")
	script := `#!/bin/sh
if [ "$1" = "hosts" ] && [ "$2" = "bootstrap" ] && [ "$3" = "user@fail" ] && [ "$4" = "--json" ]; then
  echo "connecting to fail…" >&2
  echo '{"ok":false,"error":{"code":"operational","message":"tailscale failed cleanly"}}'
  exit 1
fi
if [ "$1" = "hosts" ] && [ "$2" = "bootstrap" ] && [ "$4" = "--json" ]; then
  echo "connecting to fresh…" >&2
  echo "Sign in at https://login.tailscale.com/a/xyz" >&2
  echo '{"ok":true,"result":{"name":"fresh-box","url":"https://hk-fresh.tail1234.ts.net","canonicalUrl":"https://hk-fresh.tail1234.ts.net","transport":"tailnet","warning":"offline warning"}}'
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

	_, s, _ := newTestHostsServer(t)

	var tsLines []string
	tsDone, err := s.runHostsConnectSSH(context.Background(), "user@fresh", func(l string) {
		tsLines = append(tsLines, l)
	})
	if err != nil {
		t.Fatalf("runHostsConnectSSH error = %v", err)
	}
	if tsDone.Origin != "https://hk-fresh.tail1234.ts.net" || tsDone.Name != "fresh-box" || tsDone.Transport != hosts.TransportTailnet || tsDone.Warning != "offline warning" {
		t.Errorf("tsDone = %+v", tsDone)
	}
	if len(tsLines) != 2 || tsLines[1] != "Sign in at https://login.tailscale.com/a/xyz" {
		t.Errorf("tsLines = %v", tsLines)
	}

	if _, err := s.runHostsConnectSSH(context.Background(), "user@fail", nil); err == nil || !strings.Contains(err.Error(), "tailscale failed cleanly") {
		t.Errorf("error = %v, want JSON error message", err)
	}
}

func TestHostsClient_RoutesTsnetAndRespectsTestSeam(t *testing.T) {
	t.Run("returns s.hostsHTTPClient directly when injected", func(t *testing.T) {
		_, s, _ := newTestHostsServer(t)
		custom := &http.Client{}
		s.hostsHTTPClient = custom
		if got := s.hostsClient(); got != custom {
			t.Fatal("hostsClient() did not return injected s.hostsHTTPClient")
		}
	})

	t.Run("routes *.ts.net via tailnet.DialContext when ready and falls back otherwise", func(t *testing.T) {
		tsTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("via-tsnet"))
		}))
		defer tsTarget.Close()
		tsAddr := strings.TrimPrefix(tsTarget.URL, "http://")

		directTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("direct"))
		}))
		defer directTarget.Close()

		var dialed []string
		tc := &mockTailnetController{
			canDial: true,
			dialFn: func(ctx context.Context, network, addr string) (net.Conn, error) {
				dialed = append(dialed, addr)
				return (&net.Dialer{}).DialContext(ctx, network, tsAddr)
			},
		}
		_, s, _ := newTestHostsServer(t)
		s.SetTailnet(tc)

		client := s.hostsClient()

		// 1. *.ts.net routes through tailnet.DialContext.
		resp, err := client.Get("http://hk-peer.tail1234.ts.net/test")
		if err != nil {
			t.Fatalf("*.ts.net GET err = %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(body) != "via-tsnet" {
			t.Errorf("*.ts.net body = %q, want via-tsnet", string(body))
		}
		if len(dialed) != 1 || dialed[0] != "hk-peer.tail1234.ts.net:80" {
			t.Errorf("dialed = %v, want [hk-peer.tail1234.ts.net:80]", dialed)
		}

		// 2. Non-.ts.net (127.0.0.1) uses standard net.Dialer.
		resp2, err := client.Get(directTarget.URL)
		if err != nil {
			t.Fatalf("direct GET err = %v", err)
		}
		body2, _ := io.ReadAll(resp2.Body)
		_ = resp2.Body.Close()
		if string(body2) != "direct" || len(dialed) != 1 {
			t.Errorf("direct body=%q dialed=%v", string(body2), dialed)
		}

		// 3. Bare ts.net is excluded from tsnet routing.
		if isTsnetDialHost("ts.net:443") {
			t.Error("bare ts.net:443 must not match isTsnetDialHost")
		}
		if !isTsnetDialHost("HK-Peer.Tail1234.TS.NET:443") {
			t.Error("case-insensitive *.ts.net:443 must match isTsnetDialHost")
		}

		// 4. Redirects are refused.
		redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, directTarget.URL, http.StatusFound)
		}))
		defer redir.Close()
		respRedir, err := client.Get(redir.URL)
		if err != nil {
			t.Fatalf("redirect GET err = %v", err)
		}
		_ = respRedir.Body.Close()
		if respRedir.StatusCode != http.StatusFound {
			t.Errorf("redirect status = %d, want 302 (no follow)", respRedir.StatusCode)
		}

		// 5. When CanDial() becomes false, *.ts.net does not call DialContext.
		tc.canDial = false
		tc.dialFn = nil
		if _, err := client.Get("http://nonexistent.invalid.ts.net/"); err == nil {
			t.Error("expected dial error for non-dialable host when CanDial is false")
		}
	})
}

func TestHostsMutationsEmitHostsEvent(t *testing.T) {
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "loom2",
			"canonicalUrl": "https://hk-loom2.tail1234.ts.net",
		})
	}))
	defer peer.Close()

	_, s, _ := newTestHostsServer(t)
	s.initSSEHub()
	conn := newTestStateConn(s.sseHub, "hosts-mut-c", 16)
	s.sseHub.replayGlobalSlots(conn)
	t.Cleanup(func() { s.sseHub.dropStateConn(conn) })
	_ = drainFrames(conn.ch)
	router := s.buildRouter()

	countHostsEvents := func() []uint64 {
		var gens []uint64
		for _, f := range decodeEnvelopes(drainFrames(conn.ch)) {
			if rawStr(f, "op") == "event" && rawStr(f, "kind") == kindGlobal && rawStr(f, "type") == "hosts" {
				var p struct {
					Gen uint64 `json:"gen"`
				}
				if err := json.Unmarshal(f["data"], &p); err == nil {
					gens = append(gens, p.Gen)
				}
			}
		}
		return gens
	}

	// Add -> emits gen 1.
	if rec := doJSONPost(router, "/api/hosts/add", `{"url":"`+peer.URL+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("add -> %d %s", rec.Code, rec.Body.String())
	}
	if gens := countHostsEvents(); len(gens) != 1 || gens[0] != 1 {
		t.Fatalf("after add gens = %v, want [1]", gens)
	}

	// No-op idempotent re-add -> emits nothing.
	if rec := doJSONPost(router, "/api/hosts/add", `{"url":"`+peer.URL+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("re-add -> %d", rec.Code)
	}
	if gens := countHostsEvents(); len(gens) != 0 {
		t.Fatalf("no-op re-add emitted %v, want none", gens)
	}

	// Update URL -> emits gen 2.
	peer2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"hostname":     "loom2",
			"canonicalUrl": "https://hk-loom2-v2.tail1234.ts.net",
		})
	}))
	defer peer2.Close()
	if rec := doJSONPost(router, "/api/hosts/update-url", `{"name":"loom2","url":"`+peer2.URL+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("update-url -> %d %s", rec.Code, rec.Body.String())
	}
	if gens := countHostsEvents(); len(gens) != 1 || gens[0] != 2 {
		t.Fatalf("after update-url gens = %v, want [2]", gens)
	}

	// Remove -> emits gen 3.
	if rec := doJSONPost(router, "/api/hosts/remove", `{"name":"loom2"}`); rec.Code != http.StatusOK {
		t.Fatalf("remove -> %d", rec.Code)
	}
	if gens := countHostsEvents(); len(gens) != 1 || gens[0] != 3 {
		t.Fatalf("after remove gens = %v, want [3]", gens)
	}
}

func TestHostsLinkEndpoint(t *testing.T) {
	doLinkReq := func(router http.Handler, remoteAddr, xff, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/hosts/link", strings.NewReader(body))
		req.RemoteAddr = remoteAddr
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	t.Run("security, validation, missing canonical, and self-link gates", func(t *testing.T) {
		_, s, _ := newTestHostsServer(t)
		outboundCalls := 0
		s.hostsHTTPClient = &http.Client{
			Transport: apiRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				outboundCalls++
				return nil, errors.New("should not dial")
			}),
		}
		router := s.buildRouter()

		// Non-loopback and X-Forwarded-For -> 403 before any outbound call.
		for _, tc := range []struct {
			name, addr, xff string
		}{
			{"remote tsnet addr", "100.64.0.9:51234", ""},
			{"forwarded header", "127.0.0.1:51234", "100.64.0.9"},
		} {
			rec := doLinkReq(router, tc.addr, tc.xff, `{"peerUrl":"https://hk-a.tail1234.ts.net"}`)
			if rec.Code != http.StatusForbidden || outboundCalls != 0 {
				t.Errorf("%s: status=%d outbound=%d, want 403 and 0", tc.name, rec.Code, outboundCalls)
			}
		}

		// Validation gates -> 400.
		for _, body := range []string{"{", `{"peerUrl":"ssh://bad"}`, `{"peerUrl":"example.com"}`, `{"peerUrl":"hk-a.tail1234.ts.net/path"}`, `{"peerUrl":"https://hk-a.tail1234.ts.net","name":"-bad"}`} {
			if rec := doLinkReq(router, "127.0.0.1:51234", "", body); rec.Code != http.StatusBadRequest {
				t.Errorf("invalid body %s -> %d, want 400", body, rec.Code)
			}
		}

		// Missing local canonicalUrl -> 409 with xk tailscale on hint.
		recNoCanon := doLinkReq(router, "127.0.0.1:51234", "", `{"peerUrl":"https://hk-a.tail1234.ts.net"}`)
		if recNoCanon.Code != http.StatusConflict || !strings.Contains(recNoCanon.Body.String(), "xk tailscale on") {
			t.Errorf("missing canonical -> %d %s", recNoCanon.Code, recNoCanon.Body.String())
		}

		// Self-link -> 409.
		s.SetTailnet(&mockTailnetController{
			status: tailnet.Status{State: tailnet.StateReady, Enabled: true, CanonicalURL: "https://hk-self.tail1234.ts.net"},
		})
		s.listenPort = 6123
		router = s.buildRouter()
		if rec := doLinkReq(router, "[::1]:51234", "", `{"peerUrl":"https://hk-self.tail1234.ts.net"}`); rec.Code != http.StatusConflict {
			t.Errorf("self canonical -> %d, want 409", rec.Code)
		}
		if rec := doLinkReq(router, "127.0.0.1:51234", "", `{"peerUrl":"http://127.0.0.1:6123"}`); rec.Code != http.StatusConflict {
			t.Errorf("self loopback -> %d, want 409", rec.Code)
		}
		if outboundCalls != 0 {
			t.Errorf("outboundCalls = %d, want 0", outboundCalls)
		}
	})

	t.Run("bidirectional link, idempotency, one-way, and error mappings", func(t *testing.T) {
		_, s, hostsPath := newTestHostsServer(t)
		s.initSSEHub()
		conn := newTestStateConn(s.sseHub, "link-c", 16)
		s.sseHub.replayGlobalSlots(conn)
		t.Cleanup(func() { s.sseHub.dropStateConn(conn) })
		_ = drainFrames(conn.ch)

		s.SetTailnet(&mockTailnetController{
			status: tailnet.Status{State: tailnet.StateReady, Enabled: true, CanonicalURL: "https://hk-b.tail1234.ts.net"},
		})

		var peerCalls []string
		peerExisting := false
		peerStatus := http.StatusOK
		peerErrMsg := ""
		peerErrHint := ""
		s.hostsHTTPClient = &http.Client{
			Transport: apiRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				peerCalls = append(peerCalls, r.Method+" "+r.URL.String())
				if r.URL.Host == "unreachable.tail1234.ts.net" {
					return nil, errors.New("dial timeout")
				}
				if r.URL.Path == "/api/hosts/add" {
					if peerStatus != http.StatusOK {
						payload := map[string]string{"error": peerErrMsg}
						if peerErrHint != "" {
							payload["hint"] = peerErrHint
						}
						b, _ := json.Marshal(payload)
						return &http.Response{
							StatusCode: peerStatus,
							Body:       io.NopCloser(bytes.NewReader(b)),
						}, nil
					}
					var reqBody hostsAddRequest
					_ = json.NewDecoder(r.Body).Decode(&reqBody)
					if reqBody.URL != "https://hk-b.tail1234.ts.net" {
						t.Errorf("peer /api/hosts/add URL = %q, want https://hk-b.tail1234.ts.net", reqBody.URL)
					}
					selfName := reqBody.Name
					if selfName == "" {
						selfName = "b"
					}
					respBody, _ := json.Marshal(hostsAddResponse{
						Host:     hostListEntry{Name: selfName, URL: reqBody.URL, CanonicalURL: reqBody.URL, Transport: hosts.TransportTailnet},
						Probed:   true,
						Existing: peerExisting,
					})
					peerExisting = true
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(bytes.NewReader(respBody)),
					}, nil
				}
				if r.URL.Path == "/api/health" {
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"status":"ok","hostname":"hk-a.tail1234.ts.net","instanceName":"Loom A","canonicalUrl":"https://hk-a.tail1234.ts.net"}`)),
					}, nil
				}
				return nil, fmt.Errorf("unexpected URL %s", r.URL.String())
			}),
		}
		router := s.buildRouter()

		// 1. Bidirectional link -> 200, writes hosts.yaml, emits event: hosts.
		rec := doLinkReq(router, "127.0.0.1:51234", "", `{"peerUrl":"https://hk-a.tail1234.ts.net"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("link -> %d %s", rec.Code, rec.Body.String())
		}
		var res hostsLinkResponse
		if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
			t.Fatal(err)
		}
		if res.SelfURL != "https://hk-b.tail1234.ts.net" || res.SelfName != "b" ||
			res.PeerURL != "https://hk-a.tail1234.ts.net" || res.PeerName != "loom-a" ||
			!res.Mutual || res.ExistingOnPeer || res.ExistingLocally {
			t.Errorf("link res = %+v", res)
		}
		loaded, err := hosts.Load(hostsPath)
		if err != nil || len(loaded.Hosts) != 1 || loaded.Hosts[0].Name != "loom-a" {
			t.Errorf("hosts.yaml = %+v, err=%v", loaded.Hosts, err)
		}
		sawHostsEvent := false
		for _, f := range decodeEnvelopes(drainFrames(conn.ch)) {
			if rawStr(f, "type") == "hosts" {
				sawHostsEvent = true
			}
		}
		if !sawHostsEvent {
			t.Error("expected event: hosts after bidirectional link")
		}

		// 2. Idempotent re-link.
		rec2 := doLinkReq(router, "127.0.0.1:51234", "", `{"peerUrl":"https://hk-a.tail1234.ts.net"}`)
		if rec2.Code != http.StatusOK {
			t.Fatalf("re-link -> %d %s", rec2.Code, rec2.Body.String())
		}
		var res2 hostsLinkResponse
		_ = json.NewDecoder(rec2.Body).Decode(&res2)
		if !res2.ExistingOnPeer || !res2.ExistingLocally || !res2.Mutual {
			t.Errorf("re-link res = %+v, want existingOnPeer & existingLocally & mutual", res2)
		}

		// 3. --one-way skips local hosts.yaml mutation.
		if err := hosts.Save(hostsPath, hosts.File{}); err != nil {
			t.Fatal(err)
		}
		recOneWay := doLinkReq(router, "127.0.0.1:51234", "", `{"peerUrl":"https://hk-a.tail1234.ts.net","name":"custom-b","oneWay":true}`)
		if recOneWay.Code != http.StatusOK {
			t.Fatalf("one-way -> %d %s", recOneWay.Code, recOneWay.Body.String())
		}
		var resOW hostsLinkResponse
		_ = json.NewDecoder(recOneWay.Body).Decode(&resOW)
		if resOW.Mutual || resOW.SelfName != "custom-b" || resOW.PeerName != "" {
			t.Errorf("one-way res = %+v", resOW)
		}
		loadedOW, _ := hosts.Load(hostsPath)
		if len(loadedOW.Hosts) != 0 {
			t.Errorf("one-way mutated local hosts.yaml: %+v", loadedOW.Hosts)
		}

		// 4. Non-fatal local registration failure (name collision) returns 200 with warning.
		if err := hosts.Save(hostsPath, hosts.File{
			Hosts: []hosts.Host{{Name: "loom-a", URL: "https://other.tail1234.ts.net"}},
		}); err != nil {
			t.Fatal(err)
		}
		recWarn := doLinkReq(router, "127.0.0.1:51234", "", `{"peerUrl":"https://hk-a.tail1234.ts.net"}`)
		if recWarn.Code != http.StatusOK {
			t.Fatalf("local collision -> %d %s, want 200 with warning", recWarn.Code, recWarn.Body.String())
		}
		var resWarn hostsLinkResponse
		_ = json.NewDecoder(recWarn.Body).Decode(&resWarn)
		if resWarn.Mutual || resWarn.Warning == "" || !strings.Contains(resWarn.Warning, "local registration failed") {
			t.Errorf("local collision res = %+v", resWarn)
		}

		// 5. Scheme-less *.ts.net peerUrl normalizes to https://.
		recBare := doLinkReq(router, "127.0.0.1:51234", "", `{"peerUrl":"HK-A.tail1234.ts.net","oneWay":true}`)
		if recBare.Code != http.StatusOK {
			t.Fatalf("bare ts.net link -> %d %s", recBare.Code, recBare.Body.String())
		}
		var resBare hostsLinkResponse
		_ = json.NewDecoder(recBare.Body).Decode(&resBare)
		if resBare.PeerURL != "https://hk-a.tail1234.ts.net" {
			t.Errorf("bare ts.net PeerURL = %q, want https://hk-a.tail1234.ts.net", resBare.PeerURL)
		}

		// 6. Peer 409 conflict, peer 403 with hint, and unreachable 502.
		peerStatus = http.StatusConflict
		peerErrMsg = `a host named "b" already exists`
		if rec409 := doLinkReq(router, "127.0.0.1:51234", "", `{"peerUrl":"https://hk-a.tail1234.ts.net"}`); rec409.Code != http.StatusConflict {
			t.Errorf("peer 409 -> %d, want 409", rec409.Code)
		}
		peerStatus = http.StatusForbidden
		peerErrMsg = "forbidden: tailscale access restricted to node owner"
		peerErrHint = "Caller is a tagged Tailscale device."
		rec403 := doLinkReq(router, "127.0.0.1:51234", "", `{"peerUrl":"hk-a.tail1234.ts.net"}`)
		if rec403.Code != http.StatusBadGateway || !strings.Contains(rec403.Body.String(), peerErrHint) {
			t.Errorf("peer 403 with hint -> %d %s, want 502 with hint", rec403.Code, rec403.Body.String())
		}
		peerStatus = http.StatusOK
		peerErrHint = ""
		if rec502 := doLinkReq(router, "127.0.0.1:51234", "", `{"peerUrl":"https://unreachable.tail1234.ts.net"}`); rec502.Code != http.StatusBadGateway {
			t.Errorf("unreachable peer -> %d, want 502", rec502.Code)
		}
	})
}
