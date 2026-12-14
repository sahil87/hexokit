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
	"sync"
	"testing"

	"hexokit/internal/fabsysconfig"
)

// fabStub is a scripted fab runner for the handler tests: it records every
// argv and never reaches the real binary or ~/.fab-kit/config.yaml.
type fabStub struct {
	mu      sync.Mutex
	calls   []string
	failOn  string
	failMsg string
}

const fabStubShow = `[
 {"key":"agent.session","value":"claude","origin":"system","origin_detail":"/home/u/.fab-kit/config.yaml","status":"effective"},
 {"key":"dispatch.mode","value":"pane","origin":"system","origin_detail":"/home/u/.fab-kit/config.yaml","status":"effective"},
 {"key":"dispatch.column_width","value":45,"origin":"default","origin_detail":"","status":"effective"}
]`

func (f *fabStub) run(_ context.Context, argv ...string) ([]byte, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	joined := strings.Join(argv, " ")
	f.calls = append(f.calls, joined)
	if f.failOn != "" && strings.HasPrefix(joined, f.failOn) {
		return nil, []byte(f.failMsg), errors.New("exit 1")
	}
	switch {
	case joined == "config show --origin --json":
		return []byte(fabStubShow), nil, nil
	case joined == "config explain --json":
		return []byte(`[]`), nil, nil
	case strings.HasPrefix(joined, "config set "), strings.HasPrefix(joined, "config unset "):
		return nil, nil, nil
	}
	return nil, []byte("unscripted: " + joined), errors.New("exit 1")
}

func (f *fabStub) mutations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, "config set ") || strings.HasPrefix(c, "config unset ") {
			out = append(out, c)
		}
	}
	return out
}

func (f *fabStub) agentCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, "agent ") {
			out = append(out, c)
		}
	}
	return out
}

func fabConfigServer(stub *fabStub) *Server {
	s := &Server{logger: slog.New(slog.NewTextHandler(os.Stderr, nil)), hostname: "test"}
	if stub != nil {
		s.fabSys = fabsysconfig.New(stub.run)
	}
	return s
}

func fabPost(s *Server, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/fab-config", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.handlePostFabConfig(rec, req)
	return rec
}

func TestGetFabConfig_returnsFreshDispatchDocument(t *testing.T) {
	stub := &fabStub{}
	s := fabConfigServer(stub)
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		s.handleGetFabConfig(rec, httptest.NewRequest(http.MethodGet, "/api/fab-config", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		var doc fabsysconfig.Document
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if !doc.Installed || doc.Fields["dispatch.mode"].Origin != "system" {
			t.Errorf("document = %+v", doc)
		}
		if _, leaked := doc.Fields["agent.session"]; leaked {
			t.Errorf("agent.session leaked into the document: %+v", doc.Fields)
		}
		for _, banned := range []string{"agent_presets", `"tools"`, `"roles"`, "modelSuggestions", "toolDefaults", "effortCapable"} {
			if strings.Contains(rec.Body.String(), banned) {
				t.Errorf("body mentions %s: %s", banned, rec.Body.String())
			}
		}
	}
	shows := 0
	for _, c := range stub.calls {
		if c == "config show --origin --json" {
			shows++
		}
	}
	if shows != 2 {
		t.Errorf("show calls = %d, want 2 (every GET re-reads fab)", shows)
	}
	if got := stub.agentCalls(); len(got) != 0 {
		t.Errorf("fab agent was run: %v", got)
	}
}

func TestGetFabConfig_notInstalled(t *testing.T) {
	s := fabConfigServer(nil)
	s.fabSys = fabsysconfig.New(func(context.Context, ...string) ([]byte, []byte, error) {
		t.Fatal("fab must not run when absent")
		return nil, nil, nil
	}).WithLookPath(func(string) (string, error) { return "", errors.New("missing") })

	rec := httptest.NewRecorder()
	s.handleGetFabConfig(rec, httptest.NewRequest(http.MethodGet, "/api/fab-config", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"installed":false}` {
		t.Errorf("got %d %s, want 200 {\"installed\":false}", rec.Code, rec.Body.String())
	}
}

func TestPostFabConfig_partialMergeAndNullUnset(t *testing.T) {
	stub := &fabStub{}
	rec := fabPost(fabConfigServer(stub), `{"dispatch.mode":"headless","dispatch.column_width":null}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	got := stub.mutations()
	want := []string{"config unset dispatch.column_width --system", "config set dispatch.mode headless --system"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("mutations = %v, want %v", got, want)
	}
	var doc fabsysconfig.Document
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil || !doc.Installed {
		t.Errorf("response must be the re-read document, got %s (%v)", rec.Body.String(), err)
	}
}

func TestPostFabConfig_everyNonDispatchKeyIs400WithoutExec(t *testing.T) {
	for _, body := range []string{
		`{"agent.preset":"x"}`,
		`{"agent.session":"claude"}`,
		`{"agent.workers":"codex"}`,
		`{"agent.profiles.review.cli":"codex"}`,
		`{"agent_presets.mine.description":"d"}`,
		`{"dispatch.mode":"weird"}`,
		`{"providers.codex.native":true}`,
		`not json`,
		`null`,
	} {
		stub := &fabStub{}
		rec := fabPost(fabConfigServer(stub), body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", body, rec.Code)
		}
		if len(stub.mutations()) != 0 || len(stub.agentCalls()) != 0 {
			t.Errorf("%s: fab ran: mutations %v, agent %v", body, stub.mutations(), stub.agentCalls())
		}
	}
}

func TestPostFabConfig_fabFailureIs502WithStderr(t *testing.T) {
	stub := &fabStub{failOn: "config set dispatch.mode", failMsg: "fab: refusing to set dispatch.mode"}
	rec := fabPost(fabConfigServer(stub), `{"dispatch.mode":"pane"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "refusing to set dispatch.mode") {
		t.Errorf("body = %s, want fab's stderr verbatim", rec.Body.String())
	}
}

func TestPostFabConfig_notInstalledIs503(t *testing.T) {
	s := fabConfigServer(nil)
	s.fabSys = fabsysconfig.New(func(context.Context, ...string) ([]byte, []byte, error) {
		t.Fatal("must not run")
		return nil, nil, nil
	}).WithLookPath(func(string) (string, error) { return "", errors.New("missing") })
	if rec := fabPost(s, `{"dispatch.mode":"pane"}`); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
}

// The fab agent-config routes are gone: the preset, rename, delete, resolve
// and leftover paths no longer exist under /api/fab-config.
func TestFabConfigAgentRoutesAreRemoved(t *testing.T) {
	router := newTestRouter(&mockSessionFetcher{}, &mockTmuxOps{})
	cases := []struct{ method, path string }{
		{http.MethodGet, "/api/fab-config/presets/resolve?name=x"},
		{http.MethodPost, "/api/fab-config/presets/duplicate"},
		{http.MethodPost, "/api/fab-config/presets/rename"},
		{http.MethodPost, "/api/fab-config/presets/delete"},
		{http.MethodPost, "/api/fab-config/leftovers/move"},
		{http.MethodPost, "/api/fab-config/leftovers/clear"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`)))
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d, want 404/405 (route removed)", tc.method, tc.path, rec.Code)
		}
	}
}
