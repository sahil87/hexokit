package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hexokit/internal/codebridge"
	"hexokit/internal/tmux"
)

func postCodeOpen(t *testing.T, router http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var payload []byte
	switch v := body.(type) {
	case string:
		payload = []byte(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		payload = b
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func stubCodeOpenSeams(t *testing.T, reachable, installed bool) {
	t.Helper()
	origReach := codeServerReachableFn
	origInst := codeBridgeInstalledFn
	origHosts := codeBridgeHostsDirFn
	origCall := codeBridgeCallFn
	origPing := codeBridgePingFn
	origAlive := codeOpenPIDAliveFn
	origStat := codeOpenStatFn
	origTilde := codeOpenExpandTildeFn
	origOpt := getWindowOptionFn

	codeServerReachableFn = func(int) bool { return reachable }
	codeBridgeInstalledFn = func() bool { return installed }
	t.Cleanup(func() {
		codeServerReachableFn = origReach
		codeBridgeInstalledFn = origInst
		codeBridgeHostsDirFn = origHosts
		codeBridgeCallFn = origCall
		codeBridgePingFn = origPing
		codeOpenPIDAliveFn = origAlive
		codeOpenStatFn = origStat
		codeOpenExpandTildeFn = origTilde
		getWindowOptionFn = origOpt
	})
}

func TestCodeOpenValidationErrors(t *testing.T) {
	stubCodeOpenSeams(t, true, true)
	router := newTestRouter(&mockSessionFetcher{}, &mockTmuxOps{})

	cases := []struct {
		name string
		url  string
		body any
	}{
		{"invalid window id", "/api/windows/7/code-open", map[string]any{"path": "a.ts"}},
		{"invalid server", "/api/windows/@7/code-open?server=../etc", map[string]any{"path": "a.ts"}},
		{"malformed json", "/api/windows/@7/code-open", "{not-json"},
		{"empty path", "/api/windows/@7/code-open", map[string]any{"path": ""}},
		{"whitespace path", "/api/windows/@7/code-open", map[string]any{"path": "   "}},
		{"nul byte path", "/api/windows/@7/code-open", map[string]any{"path": "a\x00b.ts"}},
		{"overlong path", "/api/windows/@7/code-open", map[string]any{"path": strings.Repeat("a", 1025)}},
		{"negative line", "/api/windows/@7/code-open", map[string]any{"path": "a.ts", "line": -1}},
		{"negative col", "/api/windows/@7/code-open", map[string]any{"path": "a.ts", "col": -2}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postCodeOpen(t, router, tc.url, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestCodeOpenPathResolutionLadderAndFallbacks(t *testing.T) {
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "repo")
	subCwd := filepath.Join(repoDir, "app", "frontend")
	codeRootDir := filepath.Join(tmp, "coderoot")
	homeDir := filepath.Join(tmp, "home")

	for _, d := range []string{
		filepath.Join(repoDir, ".git"),
		subCwd,
		codeRootDir,
		filepath.Join(homeDir, "notes"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", homeDir)

	// Shared relative name exists in both subCwd and codeRootDir — active cwd must win.
	cwdFile := filepath.Join(subCwd, "shared.ts")
	codeRootShared := filepath.Join(codeRootDir, "shared.ts")
	codeRootOnly := filepath.Join(codeRootDir, "only-coderoot.ts")
	gitRootOnly := filepath.Join(repoDir, "app", "backend", "main.go")
	tildeFile := filepath.Join(homeDir, "notes", "todo.md")
	dirTarget := filepath.Join(subCwd, "subdir")

	if err := os.MkdirAll(filepath.Dir(gitRootOnly), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{cwdFile, codeRootShared, codeRootOnly, gitRootOnly, tildeFile} {
		if err := os.WriteFile(f, []byte("hello\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	stubCodeOpenSeams(t, true, true)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	writeHostRecord(t, state, "host-7", "@7", "default", os.Getpid(), "2026-12-18T10:00:00Z")
	codeBridgePingFn = func(context.Context, string) (codebridge.PingInfo, error) {
		return codebridge.PingInfo{Folder: codeRootDir, PID: os.Getpid(), Version: "1.0.0"}, nil
	}

	var lastReq codebridge.Request
	codeBridgeCallFn = func(_ context.Context, _ string, req codebridge.Request) (codebridge.Response, error) {
		lastReq = req
		return codebridge.Response{ID: req.ID, OK: true}, nil
	}

	ops := &mockTmuxOps{
		resolveWindowSessionResult: "work",
		listWindowsResult: []tmux.WindowInfo{
			{
				WindowID: "@7",
				CodeRoot: codeRootDir,
				Panes: []tmux.PaneInfo{
					{PaneID: "%1", Cwd: subCwd, IsActive: true},
				},
			},
		},
	}
	router := newTestRouter(&mockSessionFetcher{}, ops)

	// 1. Active pane cwd beats @rk_win_code_root.
	rec := postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{
		"path": "shared.ts",
		"line": 42,
		"col":  10,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("cwd priority status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var okBody codeOpenSuccessResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &okBody)
	if okBody.ResolvedPath != cwdFile || !okBody.LineSupported {
		t.Errorf("got %+v, want resolvedPath=%q lineSupported=true", okBody, cwdFile)
	}
	if lastReq.Command != "rk.openFile" {
		t.Errorf("bridge command = %q, want rk.openFile", lastReq.Command)
	}
	var arg openFileBridgeArg
	_ = json.Unmarshal(lastReq.Args[0], &arg)
	if arg.Path != cwdFile || arg.Line != 42 || arg.Col != 10 {
		t.Errorf("bridge arg = %+v, want path=%q line=42 col=10", arg, cwdFile)
	}

	// 2. @rk_win_code_root resolves when absent from active cwd.
	rec = postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{"path": "only-coderoot.ts"})
	_ = json.Unmarshal(rec.Body.Bytes(), &okBody)
	if rec.Code != http.StatusOK || okBody.ResolvedPath != codeRootOnly {
		t.Errorf("coderoot fallback = %d %+v, want 200 %q", rec.Code, okBody, codeRootOnly)
	}

	// 3. Derived gitRoot resolves repo-root-relative path when pane cwd is a subdir.
	rec = postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{"path": "app/backend/main.go"})
	_ = json.Unmarshal(rec.Body.Bytes(), &okBody)
	if rec.Code != http.StatusOK || okBody.ResolvedPath != gitRootOnly {
		t.Errorf("gitRoot fallback = %d %+v, want 200 %q", rec.Code, okBody, gitRootOnly)
	}

	// 4. Git diff a/ and b/ prefix fallback.
	rec = postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{"path": "b/app/backend/main.go"})
	_ = json.Unmarshal(rec.Body.Bytes(), &okBody)
	if rec.Code != http.StatusOK || okBody.ResolvedPath != gitRootOnly {
		t.Errorf("git diff b/ fallback = %d %+v, want 200 %q", rec.Code, okBody, gitRootOnly)
	}

	// 5. Tilde expansion.
	rec = postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{"path": "~/notes/todo.md"})
	_ = json.Unmarshal(rec.Body.Bytes(), &okBody)
	if rec.Code != http.StatusOK || okBody.ResolvedPath != tildeFile {
		t.Errorf("tilde expansion = %d %+v, want 200 %q", rec.Code, okBody, tildeFile)
	}

	// 6. Missing file -> 404 not_found.
	rec = postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{"path": "does-not-exist.ts"})
	var errBody codeOpenErrorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
	if rec.Code != http.StatusNotFound || errBody.Code != "not_found" {
		t.Errorf("missing file = %d %+v, want 404 not_found", rec.Code, errBody)
	}

	// 7. Directory -> 422 is_directory.
	rec = postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{"path": "subdir"})
	_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
	if rec.Code != http.StatusUnprocessableEntity || errBody.Code != "is_directory" || errBody.ResolvedPath != dirTarget {
		t.Errorf("directory = %d %+v, want 422 is_directory %q", rec.Code, errBody, dirTarget)
	}
}

func TestCodeOpenFailFastProbes(t *testing.T) {
	tmp := t.TempDir()
	filePath := filepath.Join(tmp, "a.ts")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Unreachable code-server must fail fast even with waitMs: 5000.
	stubCodeOpenSeams(t, false, true)
	router := newTestRouter(&mockSessionFetcher{}, &mockTmuxOps{})
	start := time.Now()
	rec := postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{
		"path":   filePath,
		"waitMs": 5000,
	})
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("code_server_unavailable waited %v, want fast fail", elapsed)
	}
	var errBody codeOpenErrorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
	if rec.Code != http.StatusServiceUnavailable || errBody.Code != "code_server_unavailable" || errBody.ResolvedPath != filePath {
		t.Errorf("got %d %+v, want 503 code_server_unavailable", rec.Code, errBody)
	}

	// Uninstalled bridge extension must fail fast even with waitMs: 5000.
	stubCodeOpenSeams(t, true, false)
	start = time.Now()
	rec = postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{
		"path":   filePath,
		"waitMs": 5000,
	})
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("bridge_not_installed waited %v, want fast fail", elapsed)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
	if rec.Code != http.StatusServiceUnavailable || errBody.Code != "bridge_not_installed" || errBody.ResolvedPath != filePath {
		t.Errorf("got %d %+v, want 503 bridge_not_installed", rec.Code, errBody)
	}
}

func TestCodeOpenPollWaitAndTabIsolation(t *testing.T) {
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(repoDir, "file.ts")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	stubCodeOpenSeams(t, true, true)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)

	// Another tab (@8) owns an editor on the same repoDir — @7 must NOT hijack it.
	writeHostRecord(t, state, "host-8", "@8", "default", os.Getpid(), "2026-12-18T10:00:00Z")
	codeBridgePingFn = func(context.Context, string) (codebridge.PingInfo, error) {
		return codebridge.PingInfo{Folder: repoDir, PID: os.Getpid()}, nil
	}

	ops := &mockTmuxOps{
		resolveWindowSessionResult: "work",
		listWindowsResult: []tmux.WindowInfo{
			{WindowID: "@7", CodeRoot: repoDir, Panes: []tmux.PaneInfo{{PaneID: "%1", Cwd: repoDir, IsActive: true}}},
		},
	}
	router := newTestRouter(&mockSessionFetcher{}, ops)

	rec := postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{
		"path":   "file.ts",
		"waitMs": 0,
	})
	var errBody codeOpenErrorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
	if rec.Code != http.StatusServiceUnavailable || errBody.Code != "editor_not_ready" {
		t.Fatalf("expected 503 editor_not_ready when only @8 is open, got %d %+v", rec.Code, errBody)
	}

	// Polling with waitMs > 0 succeeds as soon as @7 registers, without re-querying tmux.
	var calls atomic.Int32
	codeBridgeCallFn = func(_ context.Context, _ string, req codebridge.Request) (codebridge.Response, error) {
		calls.Add(1)
		return codebridge.Response{ID: req.ID, OK: true}, nil
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		writeHostRecord(t, state, "host-7", "@7", "default", os.Getpid(), "2026-12-18T10:00:01Z")
	}()

	rec = postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{
		"path":   "file.ts",
		"waitMs": 1500,
	})
	if rec.Code != http.StatusOK || calls.Load() != 1 {
		t.Errorf("poll wait status = %d calls = %d (%s)", rec.Code, calls.Load(), rec.Body.String())
	}
}

func TestCodeOpenFallbackToVSCodeOpenOnUnknownCommand(t *testing.T) {
	tmp := t.TempDir()
	filePath := filepath.Join(tmp, "my file.ts")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	stubCodeOpenSeams(t, true, true)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	writeHostRecord(t, state, "host-7", "@7", "default", os.Getpid(), "2026-12-18T10:00:00Z")
	codeBridgePingFn = func(context.Context, string) (codebridge.PingInfo, error) {
		return codebridge.PingInfo{Folder: tmp, PID: os.Getpid()}, nil
	}

	var seen []codebridge.Request
	codeBridgeCallFn = func(_ context.Context, _ string, req codebridge.Request) (codebridge.Response, error) {
		seen = append(seen, req)
		if req.Command == "rk.openFile" {
			return codebridge.Response{
				ID:    req.ID,
				OK:    false,
				Error: &codebridge.BridgeError{Kind: codebridge.ErrKindUnknownCommand, Message: "command 'rk.openFile' not found"},
			}, nil
		}
		return codebridge.Response{ID: req.ID, OK: true}, nil
	}

	router := newTestRouter(&mockSessionFetcher{}, &mockTmuxOps{})
	rec := postCodeOpen(t, router, "/api/windows/@7/code-open", map[string]any{
		"path": filePath,
		"line": 12,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var body codeOpenSuccessResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if !body.OK || body.LineSupported || body.ResolvedPath != filePath {
		t.Errorf("got %+v, want ok=true lineSupported=false resolvedPath=%q", body, filePath)
	}
	if len(seen) != 2 || seen[0].Command != "rk.openFile" || seen[1].Command != "vscode.open" {
		t.Fatalf("bridge calls = %+v, want rk.openFile then vscode.open", seen)
	}
	var uriArg map[string]string
	_ = json.Unmarshal(seen[1].Args[0], &uriArg)
	if !strings.HasPrefix(uriArg["$uri"], "file://") || !strings.Contains(uriArg["$uri"], "my%20file.ts") {
		t.Errorf("fallback $uri = %q, want percent-encoded file URI", uriArg["$uri"])
	}
}
