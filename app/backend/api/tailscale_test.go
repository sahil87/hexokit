package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"hexokit/internal/settings"
	"hexokit/internal/tailnet"
)

type mockTailnetController struct {
	status            tailnet.Status
	applyCalls        []tailnet.Config
	instanceNameCalls []string
	loginCalls        []string
	logoutCalls       int
	renameCalls       []string
	retryCalls        int
	loginErr          error
	logoutErr         error
	renameErr         error
	retryErr          error
	canDial           bool
	dialFn            func(ctx context.Context, network, addr string) (net.Conn, error)
}

func (m *mockTailnetController) Status() tailnet.Status {
	return m.status
}

func (m *mockTailnetController) SetInstanceName(instanceName string) {
	m.instanceNameCalls = append(m.instanceNameCalls, instanceName)
}

func (m *mockTailnetController) ApplyConfig(_ context.Context, cfg tailnet.Config) {
	m.applyCalls = append(m.applyCalls, cfg)
	m.status.Enabled = cfg.Enabled
	m.status.AllowTailnetMembers = cfg.AllowTailnetMembers
	if cfg.Hostname != "" {
		m.status.DesiredHostname = cfg.Hostname
	}
	if !cfg.Enabled {
		m.status.State = tailnet.StateOff
		m.status.URL = ""
		m.status.CanonicalURL = m.status.HostTailscaleServeURL
	} else if m.status.State == tailnet.StateOff {
		m.status.State = tailnet.StateStarting
	}
}

func (m *mockTailnetController) Login(_ context.Context, authKey string) (tailnet.Status, error) {
	m.loginCalls = append(m.loginCalls, authKey)
	if m.loginErr != nil {
		return m.status, m.loginErr
	}
	return m.status, nil
}

func (m *mockTailnetController) Logout(_ context.Context) (tailnet.Status, error) {
	m.logoutCalls++
	if m.logoutErr != nil {
		return m.status, m.logoutErr
	}
	m.status = tailnet.Status{State: tailnet.StateOff, Enabled: false}
	return m.status, nil
}

func (m *mockTailnetController) Rename(_ context.Context, hostname string) (tailnet.Status, error) {
	m.renameCalls = append(m.renameCalls, hostname)
	if m.renameErr != nil {
		return m.status, m.renameErr
	}
	m.status.DesiredHostname = hostname
	if hostname == "" {
		m.status.DesiredHostname = "hk-test-host"
	}
	return m.status, nil
}

func (m *mockTailnetController) Retry(_ context.Context) (tailnet.Status, error) {
	m.retryCalls++
	if m.retryErr != nil {
		return m.status, m.retryErr
	}
	return m.status, nil
}

func (m *mockTailnetController) CanDial() bool {
	return m.canDial || m.dialFn != nil
}

func (m *mockTailnetController) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if m.dialFn != nil {
		return m.dialFn(ctx, network, addr)
	}
	return nil, tailnet.ErrNotReady
}

func newTailscaleTestServer(t *testing.T, tc *mockTailnetController) (*Server, http.Handler) {
	t.Helper()
	isolateSettings(t)
	s := &Server{
		logger:   slog.New(slog.NewTextHandler(os.Stderr, nil)),
		sessions: &mockSessionFetcher{},
		tmux:     &mockTmuxOps{},
		hostname: "test-host",
	}
	seedTestPorts(s)
	if tc != nil {
		s.SetTailnet(tc)
	}
	return s, s.buildRouter()
}

func TestTailscaleStatusRoute(t *testing.T) {
	t.Run("unwired manager returns default StateOff", func(t *testing.T) {
		_, router := newTailscaleTestServer(t, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/tailscale/status", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var st tailnet.Status
		if err := json.NewDecoder(rec.Body).Decode(&st); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if st.State != tailnet.StateOff || st.DesiredHostname != "hk-test-host" {
			t.Errorf("status = %+v", st)
		}
	})

	t.Run("wired manager returns live status", func(t *testing.T) {
		tc := &mockTailnetController{
			status: tailnet.Status{
				State:        tailnet.StateReady,
				Enabled:      true,
				FQDN:         "hk-loom2.tail1234.ts.net",
				URL:          "https://hk-loom2.tail1234.ts.net",
				CanonicalURL: "https://hk-loom2.tail1234.ts.net",
			},
		}
		_, router := newTailscaleTestServer(t, tc)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/tailscale/status", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var st tailnet.Status
		if err := json.NewDecoder(rec.Body).Decode(&st); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if st.State != tailnet.StateReady || st.CanonicalURL != "https://hk-loom2.tail1234.ts.net" {
			t.Errorf("status = %+v", st)
		}
	})
}

func TestTailscaleLoginAndRetryRoutes(t *testing.T) {
	t.Run("409 conflict while disabled", func(t *testing.T) {
		tc := &mockTailnetController{status: tailnet.Status{State: tailnet.StateOff}}
		_, router := newTailscaleTestServer(t, tc)

		for _, path := range []string{"/api/tailscale/login", "/api/tailscale/retry"} {
			rec := postJSON(t, router, path, `{}`)
			if rec.Code != http.StatusConflict {
				t.Errorf("POST %s while disabled: status = %d, want 409", path, rec.Code)
			}
		}
		if len(tc.loginCalls) != 0 || tc.retryCalls != 0 {
			t.Errorf("disabled calls invoked controller: login=%v retry=%d", tc.loginCalls, tc.retryCalls)
		}
		if settings.Load().TailscaleEnabled {
			t.Error("login/retry flipped tailscale.enabled to true")
		}
	})

	t.Run("login accepts empty body, {}, and authKey without echoing authKey", func(t *testing.T) {
		tc := &mockTailnetController{
			status: tailnet.Status{State: tailnet.StateNeedsLogin, Enabled: true, AuthURL: "https://login.tailscale.com/a/xyz"},
		}
		_, router := newTailscaleTestServer(t, tc)
		if err := settings.Update(func(s *settings.Settings) (bool, error) { s.TailscaleEnabled = true; return true, nil }); err != nil {
			t.Fatal(err)
		}

		// Empty body
		recEmpty := httptest.NewRecorder()
		router.ServeHTTP(recEmpty, httptest.NewRequest(http.MethodPost, "/api/tailscale/login", nil))
		if recEmpty.Code != http.StatusOK {
			t.Fatalf("empty body login: status = %d", recEmpty.Code)
		}

		// AuthKey
		recKey := postJSON(t, router, "/api/tailscale/login", `{"authKey":"tskey-auth-secret"}`)
		if recKey.Code != http.StatusOK {
			t.Fatalf("authKey login: status = %d, body %s", recKey.Code, recKey.Body.String())
		}
		if strings.Contains(recKey.Body.String(), "tskey-auth-secret") {
			t.Error("login response echoed authKey")
		}
		if len(tc.loginCalls) != 2 || tc.loginCalls[1] != "tskey-auth-secret" {
			t.Errorf("loginCalls = %v", tc.loginCalls)
		}

		// Malformed JSON -> 400
		recBad := postJSON(t, router, "/api/tailscale/login", `{"authKey":`)
		if recBad.Code != http.StatusBadRequest {
			t.Errorf("malformed login JSON: status = %d, want 400", recBad.Code)
		}

		// Retry while enabled -> 200
		recRetry := postJSON(t, router, "/api/tailscale/retry", `{}`)
		if recRetry.Code != http.StatusOK || tc.retryCalls != 1 {
			t.Errorf("retry: status = %d, retryCalls = %d", recRetry.Code, tc.retryCalls)
		}
	})
}

func TestTailscaleLogoutRoute(t *testing.T) {
	tc := &mockTailnetController{
		status: tailnet.Status{State: tailnet.StateReady, Enabled: true},
	}
	_, router := newTailscaleTestServer(t, tc)
	if err := settings.Update(func(s *settings.Settings) (bool, error) { s.TailscaleEnabled = true; return true, nil }); err != nil {
		t.Fatal(err)
	}

	rec := postJSON(t, router, "/api/tailscale/logout", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout: status = %d, body %s", rec.Code, rec.Body.String())
	}
	if tc.logoutCalls != 1 {
		t.Errorf("logoutCalls = %d, want 1", tc.logoutCalls)
	}
	if settings.Load().TailscaleEnabled {
		t.Error("logout did not persist tailscale.enabled = false")
	}

	// Error from controller returns 500 and keeps settings intact.
	if err := settings.Update(func(s *settings.Settings) (bool, error) { s.TailscaleEnabled = true; return true, nil }); err != nil {
		t.Fatal(err)
	}
	tc.logoutErr = errors.New("logout failed")
	recErr := postJSON(t, router, "/api/tailscale/logout", `{}`)
	if recErr.Code != http.StatusInternalServerError {
		t.Errorf("logout failure: status = %d, want 500", recErr.Code)
	}
}

func TestTailscaleRenameRoute(t *testing.T) {
	tc := &mockTailnetController{
		status: tailnet.Status{State: tailnet.StateReady, Enabled: true, DesiredHostname: "hk-test-host"},
	}
	_, router := newTailscaleTestServer(t, tc)

	// Invalid hostname -> 400 with zero writes.
	for _, body := range []string{`{"hostname":"Bad.Name"}`, `{"hostname":"-bad"}`, `{}`, `{"hostname":42}`, `bad json`} {
		rec := postJSON(t, router, "/api/tailscale/rename", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("POST %s: status = %d, want 400", body, rec.Code)
		}
	}
	if len(tc.renameCalls) != 0 || settings.Load().TailscaleHostname != "" {
		t.Fatalf("invalid rename mutated state: calls=%v host=%q", tc.renameCalls, settings.Load().TailscaleHostname)
	}

	// Valid hostname -> persists and renames live.
	rec := postJSON(t, router, "/api/tailscale/rename", `{"hostname":"hk-custom"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid rename: status = %d, body %s", rec.Code, rec.Body.String())
	}
	if settings.Load().TailscaleHostname != "hk-custom" {
		t.Errorf("persisted TailscaleHostname = %q, want hk-custom", settings.Load().TailscaleHostname)
	}
	if len(tc.renameCalls) != 1 || tc.renameCalls[0] != "hk-custom" {
		t.Errorf("renameCalls = %v", tc.renameCalls)
	}

	// Null resets to derived default.
	recNull := postJSON(t, router, "/api/tailscale/rename", `{"hostname":null}`)
	if recNull.Code != http.StatusOK {
		t.Fatalf("null rename: status = %d, body %s", recNull.Code, recNull.Body.String())
	}
	if settings.Load().TailscaleHostname != "" {
		t.Errorf("persisted TailscaleHostname after null = %q, want empty", settings.Load().TailscaleHostname)
	}
	if len(tc.renameCalls) != 2 || tc.renameCalls[1] != "" {
		t.Errorf("renameCalls = %v", tc.renameCalls)
	}
}
