package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hexokit/internal/hop"
	"hexokit/internal/sessions"
)

type mockHopOps struct {
	listRes  hop.ListResult
	listErr  error
	scanRes  hop.ScanResult
	scanErr  error
	addRes   hop.ScanResult
	addErr   error
	cloneRes hop.CloneResult
	cloneErr error

	scanCalled  bool
	scanDir     string
	scanDepth   int
	addCalled   bool
	addDir      string
	addGroup    string
	cloneCalled bool
	cloneName   string
}

func (m *mockHopOps) List(context.Context) (hop.ListResult, error) {
	return m.listRes, m.listErr
}

func (m *mockHopOps) Scan(_ context.Context, dir string, depth int) (hop.ScanResult, error) {
	m.scanCalled = true
	m.scanDir = dir
	m.scanDepth = depth
	return m.scanRes, m.scanErr
}

func (m *mockHopOps) Add(_ context.Context, dir, group string) (hop.ScanResult, error) {
	m.addCalled = true
	m.addDir = dir
	m.addGroup = group
	return m.addRes, m.addErr
}

func (m *mockHopOps) Clone(_ context.Context, name string) (hop.CloneResult, error) {
	m.cloneCalled = true
	m.cloneName = name
	return m.cloneRes, m.cloneErr
}

func newHopTestRouter(ops HopOps) http.Handler {
	return NewTestRouterWithHop(
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		&mockSessionFetcher{result: []sessions.ProjectSession{}},
		&mockTmuxOps{},
		ops,
		"test-host",
	)
}

func TestHopRepos_StatesAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		listRes    hop.ListResult
		listErr    error
		wantStatus int
		wantState  hop.Status
	}{
		{
			name:       "missing returns 200",
			listRes:    hop.ListResult{Status: hop.StatusMissing, Repos: []hop.Repo{}},
			wantStatus: http.StatusOK,
			wantState:  hop.StatusMissing,
		},
		{
			name:       "unconfigured returns 200",
			listRes:    hop.ListResult{Status: hop.StatusUnconfigured, ConfigPath: "/u/.config/hop/hop.yaml", Repos: []hop.Repo{}},
			wantStatus: http.StatusOK,
			wantState:  hop.StatusUnconfigured,
		},
		{
			name: "ready returns 200",
			listRes: hop.ListResult{
				Status: hop.StatusReady,
				Repos:  []hop.Repo{{Name: "hexokit", Path: "/u/code/sahil87/hexokit", Group: "sahil87", Cloned: true}},
			},
			wantStatus: http.StatusOK,
			wantState:  hop.StatusReady,
		},
		{
			name:       "execution failure returns 500",
			listErr:    errors.New("boom"),
			wantStatus: http.StatusInternalServerError,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := newHopTestRouter(&mockHopOps{listRes: tc.listRes, listErr: tc.listErr})
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/hop/repos", nil)
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus == http.StatusOK {
				var got hop.ListResult
				if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
					t.Fatal(err)
				}
				if got.Status != tc.wantState {
					t.Errorf("status = %q, want %q", got.Status, tc.wantState)
				}
				if got.Repos == nil {
					t.Error("repos should never be null")
				}
			}
		})
	}
}

func TestHopScan(t *testing.T) {
	t.Run("defaults dir to ~/code", func(t *testing.T) {
		ops := &mockHopOps{
			scanRes: hop.ScanResult{
				ListResult: hop.ListResult{Status: hop.StatusReady, Repos: []hop.Repo{{Name: "hexokit"}}},
				Output:     "registered 1",
			},
		}
		router := newHopTestRouter(ops)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/hop/scan", strings.NewReader(`{}`))
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if !ops.scanCalled || ops.scanDir != "~/code" {
			t.Errorf("scanCalled=%v scanDir=%q, want ~/code", ops.scanCalled, ops.scanDir)
		}
	})

	t.Run("invalid JSON or depth returns 400", func(t *testing.T) {
		ops := &mockHopOps{}
		router := newHopTestRouter(ops)

		for _, body := range []string{"{", `{"dir":"~/code","depth":-1}`, `{"dir":"~/code","depth":6}`} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/hop/scan", strings.NewReader(body))
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("body %s status = %d, want 400", body, rec.Code)
			}
		}
		if ops.scanCalled {
			t.Fatal("Scan called despite invalid request")
		}
	})

	t.Run("hop validation or missing errors map to 400", func(t *testing.T) {
		for _, err := range []error{hop.ErrInvalidInput, hop.ErrHopMissing} {
			ops := &mockHopOps{scanErr: err}
			router := newHopTestRouter(ops)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/hop/scan", strings.NewReader(`{"dir":"~/missing"}`))
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("err %v status = %d, want 400", err, rec.Code)
			}
		}
	})
}

func TestHopAdd(t *testing.T) {
	t.Run("valid request succeeds", func(t *testing.T) {
		ops := &mockHopOps{
			addRes: hop.ScanResult{
				ListResult: hop.ListResult{Status: hop.StatusReady, Repos: []hop.Repo{{Name: "proj", Group: "tools"}}},
				Output:     "added proj",
			},
		}
		router := newHopTestRouter(ops)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/hop/add", strings.NewReader(`{"dir":"~/code/proj","group":"tools"}`))
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if !ops.addCalled || ops.addDir != "~/code/proj" || ops.addGroup != "tools" {
			t.Errorf("addCalled=%v dir=%q group=%q", ops.addCalled, ops.addDir, ops.addGroup)
		}
	})

	t.Run("empty dir or invalid JSON returns 400", func(t *testing.T) {
		ops := &mockHopOps{}
		router := newHopTestRouter(ops)
		for _, body := range []string{"", "{", `{"dir":""}`} {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/hop/add", strings.NewReader(body))
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("body %q status = %d, want 400", body, rec.Code)
			}
		}
		if ops.addCalled {
			t.Fatal("Add called despite invalid input")
		}
	})
}

func TestHopClone(t *testing.T) {
	t.Run("unknown repo returns 400 without spawning clone", func(t *testing.T) {
		ops := &mockHopOps{cloneErr: hop.ErrRepoNotFound}
		router := newHopTestRouter(ops)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/hop/clone", strings.NewReader(`{"name":"git@evil/repo"}`))
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("empty name returns 400 before calling ops", func(t *testing.T) {
		ops := &mockHopOps{}
		router := newHopTestRouter(ops)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/hop/clone", strings.NewReader(`{"name":"  "}`))
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if ops.cloneCalled {
			t.Fatal("Clone called on empty name")
		}
	})

	t.Run("known repo returns 200", func(t *testing.T) {
		ops := &mockHopOps{
			cloneRes: hop.CloneResult{
				OK:   true,
				Repo: hop.Repo{Name: "planner", Path: "/u/code/sahil87/planner", Group: "sahil87", Cloned: true},
			},
		}
		router := newHopTestRouter(ops)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/hop/clone", strings.NewReader(`{"name":"planner"}`))
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		var got hop.CloneResult
		if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if !got.OK || !got.Repo.Cloned || got.Repo.Name != "planner" {
			t.Errorf("got = %+v", got)
		}
	})
}
