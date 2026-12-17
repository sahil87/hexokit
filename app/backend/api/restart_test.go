package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hexokit/internal/daemon"
	"hexokit/internal/selfpath"
)

func newRestartServer(version string) *Server {
	return &Server{logger: slog.Default(), version: version}
}

func postRestart(t *testing.T, s *Server) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/restart", nil)
	s.handleRestart(rec, req)
	return rec
}

// TestHandleRestartAcceptedSpawns verifies a non-dev restart returns
// 202 {"status":"restarting","watch":{…}} and runs `rk daemon restart` in the
// `restart` job window via the shared runJobFn seam (260812-z1ya). No brew
// requirement — a plain (non-Cellar) self path still restarts.
func TestHandleRestartAcceptedSpawns(t *testing.T) {
	var rec jobRecord
	withSeams(t, "/usr/local/bin/run-kit", nil, "", errNoShll, recordingJob(&rec))
	s := newRestartServer("0.5.3")

	res := postRestart(t, s)

	if res.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body=%s)", res.Code, res.Body.String())
	}
	assertJobBody(t, res, "restarting", "restart")
	if !rec.called {
		t.Fatalf("expected a job spawn")
	}
	if rec.window != "restart" {
		t.Errorf("job window = %q, want restart", rec.window)
	}
	want := []string{"/usr/local/bin/run-kit", "daemon", "restart"}
	if strings.Join(rec.argv, " ") != strings.Join(want, " ") {
		t.Errorf("job argv = %v, want %v", rec.argv, want)
	}
}

// TestHandleRestartDevReturns409 verifies the "dev" version is refused with
// 409 and does NOT spawn (a dev serve process must not bounce the real daemon).
func TestHandleRestartDevReturns409(t *testing.T) {
	var rec jobRecord
	withSeams(t, "/usr/local/bin/run-kit", nil, "", errNoShll, recordingJob(&rec))
	s := newRestartServer("dev")

	res := postRestart(t, s)

	if res.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 for the dev version (body=%s)", res.Code, res.Body.String())
	}
	if rec.called {
		t.Errorf("must not spawn rk daemon restart on the dev version")
	}
}

// TestHandleRestartDaemonDown409 verifies the daemon gate: with the rk-daemon
// tmux server down, restart refuses 409 (the managed job window is the only
// spawn mechanism — intake decision 1, no detached-spawn fallback).
func TestHandleRestartDaemonDown409(t *testing.T) {
	var rec jobRecord
	withSeams(t, "/usr/local/bin/run-kit", nil, "", errNoShll, recordingJob(&rec))
	daemonRunningFn = func() bool { return false }
	s := newRestartServer("0.5.3")

	res := postRestart(t, s)

	if res.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 when the daemon is not running (body=%s)", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "xk serve -d") {
		t.Errorf("error body = %q, want it to name the fix (rk serve -d)", res.Body.String())
	}
	if rec.called {
		t.Error("must not spawn the restart job when the daemon is not running")
	}
}

// TestHandleRestartAlreadyRunning200 verifies the in-flight contract: with a
// live restart window (RunJob reports started=false) the handler answers 200
// already-running with the existing window's target instead of respawning.
func TestHandleRestartAlreadyRunning200(t *testing.T) {
	withSeams(t, "/usr/local/bin/run-kit", nil, "", errNoShll,
		func(_ context.Context, window string, _ []string) (daemon.JobTarget, bool, error) {
			return daemon.JobTarget{Server: "rk-daemon", Session: "rk-jobs", Window: window, WindowID: "@5"}, false, nil
		})
	s := newRestartServer("0.5.3")

	res := postRestart(t, s)

	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 already-running (body=%s)", res.Code, res.Body.String())
	}
	assertJobBody(t, res, "already-running", "restart")
}

// TestHandleRestartSpawnError502 verifies spawn-before-respond: a RunJob
// failure is a reportable 502 (the window survives the daemon restart, so the
// response is no longer committed before the spawn).
func TestHandleRestartSpawnError502(t *testing.T) {
	withSeams(t, "/usr/local/bin/run-kit", nil, "", errNoShll,
		func(context.Context, string, []string) (daemon.JobTarget, bool, error) {
			return daemon.JobTarget{}, false, errors.New("boom")
		})
	s := newRestartServer("0.5.3")

	res := postRestart(t, s)

	if res.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 on a spawn error (body=%s)", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Body.String(), "boom") {
		t.Errorf("error body = %q, want the spawn failure reason", res.Body.String())
	}
}

// TestHandleRestartDeletedCellarFallsBackToShll verifies that a daemon whose
// original Homebrew Cellar binary was deleted during a Brew → shll migration
// restarts using ~/.local/share/shll/bin/hexokit instead of spawning a dead path.
func TestHandleRestartDeletedCellarFallsBackToShll(t *testing.T) {
	home := t.TempDir()
	shllBin := filepath.Join(home, ".local", "share", "shll", "bin", "hexokit")
	if err := os.MkdirAll(filepath.Dir(shllBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shllBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("SHLL_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", home)

	var rec jobRecord
	deletedCellar := filepath.Join(t.TempDir(), "Cellar", "hexokit", "3.43.4", "bin", "hexokit")
	withSeams(t, deletedCellar, nil, "", errNoShll, recordingJob(&rec))
	resolveRestartHexokitFn = selfpath.ResolveRestartHexokit
	s := newRestartServer("3.43.4")

	res := postRestart(t, s)

	if res.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (body=%s)", res.Code, res.Body.String())
	}
	want := []string{shllBin, "daemon", "restart"}
	if strings.Join(rec.argv, " ") != strings.Join(want, " ") {
		t.Errorf("job argv = %v, want %v", rec.argv, want)
	}
}

// TestHandleRestartUnresolvableBinaryReturns502 verifies that when neither the
// running executable nor any fallback exists, POST /api/restart fails with 502
// instead of spawning a doomed job window.
func TestHandleRestartUnresolvableBinaryReturns502(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("SHLL_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	var rec jobRecord
	withSeams(t, "/gone/Cellar/hexokit/3.43.4/bin/hexokit", nil, "", errNoShll, recordingJob(&rec))
	resolveRestartHexokitFn = selfpath.ResolveRestartHexokit
	s := newRestartServer("3.43.4")

	res := postRestart(t, s)

	if res.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body=%s)", res.Code, res.Body.String())
	}
	if rec.called {
		t.Error("must not call RunJob when restart binary cannot be resolved")
	}
}
