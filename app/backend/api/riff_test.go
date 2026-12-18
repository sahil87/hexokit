package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"hexokit/internal/riff"
	"hexokit/internal/settings"
	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

// mockRiffEngine records the Options it was called with and returns a canned
// Result/err. This is the DEDICATED riff mock — the shared mockTmuxOps is not
// touched (the RiffEngine seam is a separate Server dependency).
type mockRiffEngine struct {
	called  bool
	calls   int
	gotOpts riff.Options
	result  riff.Result
	err     error
}

func (m *mockRiffEngine) Spawn(ctx context.Context, opts riff.Options) (riff.Result, error) {
	m.called = true
	m.calls++
	m.gotOpts = opts
	if m.err != nil {
		return riff.Result{}, m.err
	}
	return m.result, nil
}

// The router the fork/spawn tests use: the fixture facts wired behind the
// capability gates, exactly as the daemon runs them.
func newTestRouterWithRiff(t *testing.T, sf SessionFetcher, ops TmuxOps, engine RiffEngine) http.Handler {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	router, s := NewTestRouterWithRiffAndServer(logger, sf, ops, engine, "test-host")
	chatRig(t, s, nil)
	return router
}

// gitRepoDir creates a temp dir containing a .git marker so config.FindGitRoot
// resolves it as a repo root. Returns the dir.
func gitRepoDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	return dir
}

// windowsWithActivePaneCwd builds a one-window, one-active-pane ListWindows
// result whose active pane cwd is `cwd` — the repo-root derivation input.
func windowsWithActivePaneCwd(cwd string) []tmux.WindowInfo {
	return []tmux.WindowInfo{
		{
			Index:          0,
			WindowID:       "@0",
			Name:           "main",
			WorktreePath:   cwd,
			IsActiveWindow: true,
			Panes: []tmux.PaneInfo{
				{PaneID: "%0", PaneIndex: 0, Cwd: cwd, IsActive: true},
			},
		},
	}
}

func postRiff(t *testing.T, ops *mockTmuxOps, engine RiffEngine, body string) *httptest.ResponseRecorder {
	t.Helper()
	router := newTestRouterWithRiff(t, &mockSessionFetcher{}, ops, engine)
	req := httptest.NewRequest(http.MethodPost, "/api/riff?server=work", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// TestRiffSpawnSuccess: a valid POST with a repo-backed session returns 200 with
// {server, session, window, windowId} and feeds the engine the derived repo root.
func TestRiffSpawnSuccess(t *testing.T) {
	repo := gitRepoDir(t)
	stubForkHead(t, testForkHead, nil)
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	engine := &mockRiffEngine{result: riff.Result{
		Server:     "work",
		Session:    "mysess",
		WindowName: "riff-swift-fox",
		WindowID:   "@7",
	}}

	rec := postRiff(t, ops, engine, `{"task":"fix the bug","session":"mysess"}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !engine.called {
		t.Fatal("engine.Spawn was not called")
	}
	if engine.gotOpts.RepoRoot != repo {
		t.Errorf("engine RepoRoot = %q, want derived %q", engine.gotOpts.RepoRoot, repo)
	}
	if engine.gotOpts.Server != "work" {
		t.Errorf("engine Server = %q, want work", engine.gotOpts.Server)
	}
	if engine.gotOpts.Session != "mysess" {
		t.Errorf("engine Session = %q, want mysess", engine.gotOpts.Session)
	}
	// Task text reaches the engine verbatim (the shell-escape happens inside the
	// engine's buildSkillShellString, unit-tested in internal/riff).
	if engine.gotOpts.Task != "fix the bug" {
		t.Errorf("engine Task = %q, want 'fix the bug'", engine.gotOpts.Task)
	}

	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal body: %v", err)
	}
	if got["server"] != "work" || got["session"] != "mysess" || got["window"] != "riff-swift-fox" || got["windowId"] != "@7" {
		t.Errorf("response = %v, want {server:work, session:mysess, window:riff-swift-fox, windowId:@7}", got)
	}
}

// TestRiffSpawnDefaultsWhereWorktree: omitting `where` defaults it to "worktree"
// at the handler, so the engine always sees an explicit mode (mockup-v2 R5).
func TestRiffSpawnDefaultsWhereWorktree(t *testing.T) {
	repo := gitRepoDir(t)
	stubForkHead(t, testForkHead, nil)
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-x", WindowID: "@1"}}
	rec := postRiff(t, ops, engine, `{"session":"s"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if engine.gotOpts.Where != "worktree" {
		t.Errorf("engine Where = %q, want defaulted \"worktree\"", engine.gotOpts.Where)
	}
}

// TestRiffSpawnCheckoutRoleForwarded: where=checkout + role reach the engine
// verbatim; worktreeName is omitted for checkout.
func TestRiffSpawnCheckoutRoleForwarded(t *testing.T) {
	repo := gitRepoDir(t)
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-repo", WindowID: "@3"}}
	rec := postRiff(t, ops, engine, `{"session":"s","where":"checkout","role":"review"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if engine.gotOpts.Where != "checkout" {
		t.Errorf("engine Where = %q, want checkout", engine.gotOpts.Where)
	}
	if engine.gotOpts.Role != "review" {
		t.Errorf("engine Role = %q, want review", engine.gotOpts.Role)
	}
	if engine.gotOpts.WorktreeName != "" {
		t.Errorf("engine WorktreeName = %q, want empty for checkout", engine.gotOpts.WorktreeName)
	}
}

// TestRiffSpawnWorktreeNameForwarded: a worktree-mode name reaches the engine.
func TestRiffSpawnWorktreeNameForwarded(t *testing.T) {
	repo := gitRepoDir(t)
	stubForkHead(t, testForkHead, nil)
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-my-agent", WindowID: "@4"}}
	rec := postRiff(t, ops, engine, `{"session":"s","where":"worktree","worktreeName":"my-agent"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if engine.gotOpts.WorktreeName != "my-agent" {
		t.Errorf("engine WorktreeName = %q, want my-agent", engine.gotOpts.WorktreeName)
	}
}

// TestRiffSpawnRoleAnyRepo: POST /api/riff stays permissive about the role: a
// well-formed role, registered with gig or not, is accepted for any repo (gig
// resolves an unknown role as a worker) and reaches the engine verbatim.
func TestRiffSpawnRoleAnyRepo(t *testing.T) {
	repo := gitRepoDir(t) // git repo, no fab config
	stubForkHead(t, testForkHead, nil)
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-x", WindowID: "@2"}}
	rec := postRiff(t, ops, engine, `{"session":"s","role":"not-registered_1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !engine.called {
		t.Fatal("engine.Spawn should be called — the role is accepted, not gated, on POST")
	}
	if engine.gotOpts.Role != "not-registered_1" {
		t.Errorf("engine Role = %q, want not-registered_1 (forwarded verbatim)", engine.gotOpts.Role)
	}
}

// The fab-era tier field is gone: it no longer reaches the engine as a role.
func TestRiffSpawnIgnoresTheRetiredTierField(t *testing.T) {
	repo := gitRepoDir(t)
	stubForkHead(t, testForkHead, nil)
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-x", WindowID: "@2"}}
	rec := postRiff(t, ops, engine, `{"session":"s","tier":"doing"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if engine.gotOpts.Role != "" {
		t.Errorf("engine Role = %q, want empty (tier is no longer a field)", engine.gotOpts.Role)
	}
}

// TestRiffSpawnNewFieldValidation: the three mockup-v2 fields are validated
// BEFORE any subprocess/repo derivation — each bad input is a 400 with no engine
// call (nothing created). A gitRepoDir cwd is supplied so a passing field-check
// would proceed; the 400 must come from the field validation, not the repo check.
func TestRiffSpawnNewFieldValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "unknown where", body: `{"session":"s","where":"sideways"}`},
		{name: "worktreeName with checkout", body: `{"session":"s","where":"checkout","worktreeName":"x"}`},
		{name: "forbidden worktreeName char", body: `{"session":"s","worktreeName":"bad;name"}`},
		{name: "worktreeName with colon", body: `{"session":"s","worktreeName":"a:b"}`},
		{name: "worktreeName leading hyphen", body: `{"session":"s","worktreeName":"-agent"}`},
		{name: "worktreeName with slash", body: `{"session":"s","worktreeName":"a/b"}`},
		{name: "worktreeName with space", body: `{"session":"s","worktreeName":"a b"}`},
		{name: "forbidden role char", body: `{"session":"s","role":"a b"}`},
		{name: "role leading hyphen", body: `{"session":"s","role":"-doing"}`},
		{name: "role too long", body: `{"session":"s","role":"` + strings.Repeat("a", 65) + `"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := gitRepoDir(t)
			ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
			engine := &mockRiffEngine{}
			rec := postRiff(t, ops, engine, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
			if engine.called {
				t.Error("engine.Spawn should NOT be called on an invalid new-field value")
			}
		})
	}
}

// TestRiffSpawnTaskWithSingleQuote: a task containing a single quote reaches the
// engine verbatim (the escaping is the engine's concern; the handler must not
// mangle it).
func TestRiffSpawnTaskWithSingleQuote(t *testing.T) {
	repo := gitRepoDir(t)
	stubForkHead(t, testForkHead, nil)
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-x", WindowID: "@1"}}

	rec := postRiff(t, ops, engine, `{"task":"it's a test","session":"s"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if engine.gotOpts.Task != "it's a test" {
		t.Errorf("engine Task = %q, want \"it's a test\"", engine.gotOpts.Task)
	}
}

// TestRiffSpawnEmptySession: an empty/invalid session is a 400 before any engine
// call.
func TestRiffSpawnEmptySession(t *testing.T) {
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(gitRepoDir(t))}
	engine := &mockRiffEngine{}
	rec := postRiff(t, ops, engine, `{"task":"x","session":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if engine.called {
		t.Error("engine.Spawn should NOT be called on invalid session")
	}
}

// TestRiffSpawnNonRepoCwd: a session whose active-pane cwd is not inside a git
// repo is a 400 whose message NAMES the offending cwd (R5), and the engine is
// never called (nothing created).
func TestRiffSpawnNonRepoCwd(t *testing.T) {
	nonRepo := t.TempDir() // no .git
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(nonRepo)}
	engine := &mockRiffEngine{}
	rec := postRiff(t, ops, engine, `{"session":"mysess"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), nonRepo) {
		t.Errorf("400 body should name the non-repo cwd %q; got %s", nonRepo, rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn should NOT be called when cwd is not a git repo")
	}
}

// TestRiffSpawnEmptyPaneCwdFallsBackToWorktreePath: a window whose panes report
// an empty #{pane_current_path} must fall through to the window's WorktreePath
// rather than clobber it with "" (which would produce a spurious "no active
// pane" 400 even though a repo-backed WorktreePath was present). Regression
// guard for the deriveRepoRoot pane-cwd override bug.
func TestRiffSpawnEmptyPaneCwdFallsBackToWorktreePath(t *testing.T) {
	repo := gitRepoDir(t)
	stubForkHead(t, testForkHead, nil)
	windows := []tmux.WindowInfo{
		{
			Index:          0,
			WindowID:       "@0",
			Name:           "main",
			WorktreePath:   repo,
			IsActiveWindow: true,
			// Active pane exists but its cwd came back blank — the fallback to
			// WorktreePath must still resolve the repo root.
			Panes: []tmux.PaneInfo{
				{PaneID: "%0", PaneIndex: 0, Cwd: "", IsActive: true},
			},
		},
	}
	ops := &mockTmuxOps{listWindowsResult: windows}
	engine := &mockRiffEngine{result: riff.Result{
		Server: "work", Session: "mysess", WindowName: "riff-x", WindowID: "@1",
	}}
	rec := postRiff(t, ops, engine, `{"session":"mysess"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !engine.called {
		t.Fatal("engine.Spawn was not called — WorktreePath fallback did not resolve the repo root")
	}
	if engine.gotOpts.RepoRoot != repo {
		t.Errorf("engine RepoRoot = %q, want WorktreePath fallback %q", engine.gotOpts.RepoRoot, repo)
	}
}

// TestRiffSpawnSessionReadError: a tmux read failure for the target session
// (nonexistent/gone session) is a 400 naming the session, not a raw 500, and the
// engine is never called.
func TestRiffSpawnSessionReadError(t *testing.T) {
	ops := &mockTmuxOps{listWindowsErr: errors.New("no such session: ghost")}
	engine := &mockRiffEngine{}
	rec := postRiff(t, ops, engine, `{"session":"ghost"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "ghost") {
		t.Errorf("400 body should name the session %q; got %s", "ghost", rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn should NOT be called when the session read fails")
	}
}

// TestRiffSpawnUnknownPreset: the engine returns a validation-class ExitCodeError
// for an unknown riff preset; the handler maps it to 400.
func TestRiffSpawnUnknownPreset(t *testing.T) {
	repo := gitRepoDir(t)
	stubForkHead(t, testForkHead, nil)
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	engine := &mockRiffEngine{err: riff.ValidationErr("run-kit riff: unknown riff preset %q (defined: %s)", "nope", "blank, discuss, incognito")}
	rec := postRiff(t, ops, engine, `{"riff_preset":"nope","session":"mysess"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
}

// TestRiffSpawnRiffPresetBodyField: the body field `riff_preset` reaches the
// engine as Options.RiffPreset; the legacy `preset` field is read when
// `riff_preset` is absent and accepted alongside it when the two agree.
func TestRiffSpawnRiffPresetBodyField(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"riff_preset", `{"session":"mysess","riff_preset":"discuss"}`, "discuss"},
		{"legacy preset only", `{"session":"mysess","preset":"discuss"}`, "discuss"},
		{"both equal", `{"session":"mysess","preset":"discuss","riff_preset":"discuss"}`, "discuss"},
		{"neither", `{"session":"mysess"}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := gitRepoDir(t)
			stubForkHead(t, testForkHead, nil)
			ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
			engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "mysess", WindowName: "riff-x", WindowID: "@7"}}
			rec := postRiff(t, ops, engine, tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			if engine.gotOpts.RiffPreset != tc.want {
				t.Errorf("engine RiffPreset = %q, want %q", engine.gotOpts.RiffPreset, tc.want)
			}
		})
	}
}

// TestRiffSpawnPresetDisagreement: a legacy `preset` that differs from
// `riff_preset` is a 400 before the repo root is derived or the engine runs.
func TestRiffSpawnPresetDisagreement(t *testing.T) {
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(gitRepoDir(t))}
	engine := &mockRiffEngine{}
	rec := postRiff(t, ops, engine, `{"session":"mysess","preset":"a","riff_preset":"b"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "riff_preset and preset disagree") {
		t.Errorf("body = %s, want the disagreement message", rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn ran despite the disagreement")
	}
}

// TestRiffSpawnSubprocessError: a subprocess-class engine failure maps to 500.
func TestRiffSpawnSubprocessError(t *testing.T) {
	repo := gitRepoDir(t)
	stubForkHead(t, testForkHead, nil)
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	engine := &mockRiffEngine{err: riff.SubprocessErr("run-kit riff: wt create failed")}
	rec := postRiff(t, ops, engine, `{"session":"mysess"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body=%s", rec.Code, rec.Body.String())
	}
}

// --- GET /api/riff/presets ---

func getRiffPresets(t *testing.T, ops *mockTmuxOps, session string) *httptest.ResponseRecorder {
	t.Helper()
	// Isolate the config root so the default preset source (the settings-backed
	// merged view) deterministically returns the built-ins; tests wanting a
	// custom table override the seam via stubLoadRiffPresets.
	t.Setenv(settings.ConfigDirEnv, t.TempDir())
	router := newTestRouterWithRiff(t, &mockSessionFetcher{}, ops, &mockRiffEngine{})
	req := httptest.NewRequest(http.MethodGet, "/api/riff/presets?server=work&session="+session, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// stubLoadRiffPresets points the presets endpoint's source seam at a fixed
// table for the test's duration.
func stubLoadRiffPresets(t *testing.T, presets []settings.RiffPreset) {
	t.Helper()
	orig := loadRiffPresets
	loadRiffPresets = func() []settings.RiffPreset { return presets }
	t.Cleanup(func() { loadRiffPresets = orig })
}

// TestRiffPresetsSuccess: the endpoint returns the merged presets — the three
// built-ins in canonical order, then user additions — each {name, layout: "",
// paneCount: 1} (every preset is exactly one skill pane).
func TestRiffPresetsSuccess(t *testing.T) {
	repo := gitRepoDir(t)
	stubLoadRiffPresets(t, append(append([]settings.RiffPreset{}, settings.BuiltinRiffPresets...),
		settings.RiffPreset{Name: "review", Skill: "/code-review high"}))
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}

	rec := getRiffPresets(t, ops, "mysess")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &keys); err != nil {
		t.Fatalf("unmarshal keys: %v", err)
	}
	if _, ok := keys["riff_presets"]; !ok {
		t.Errorf("response keys = %v, want riff_presets", keys)
	}
	if _, ok := keys["presets"]; ok {
		t.Errorf("response carries a legacy presets key: %s", rec.Body.String())
	}
	var got struct {
		Presets []riffPresetSummary `json:"riff_presets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	wantNames := []string{"discuss", "incognito", "blank", "review"}
	if len(got.Presets) != len(wantNames) {
		t.Fatalf("presets = %v, want %d", got.Presets, len(wantNames))
	}
	for i, want := range wantNames {
		if got.Presets[i].Name != want {
			t.Errorf("presets[%d].Name = %q, want %q (canonical order, additions last)", i, got.Presets[i].Name, want)
		}
		if got.Presets[i].Layout != "" || got.Presets[i].PaneCount != 1 {
			t.Errorf("presets[%d] = %+v, want layout \"\" and paneCount 1", i, got.Presets[i])
		}
	}
}

// stubGig puts a fake gig first on PATH for the test's duration.
func stubGig(t *testing.T, g testutil.GigStub) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	testutil.WriteGig(t, dir, g)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

const gigRoleLsShipped = `{"schema":1,"result":[{"name":"session","source":"shipped"},{"name":"worker","source":"shipped"},{"name":"review","source":"shipped"},{"name":"fast","source":"shipped"}]}`

// TestRiffPresetsRoles: the presets response carries the role names from
// `gig role ls --json` in gig's order, for ANY git repo (no fab project needed).
func TestRiffPresetsRoles(t *testing.T) {
	repo := gitRepoDir(t) // no fab config
	stubGig(t, testutil.GigStub{RoleLs: gigRoleLsShipped})
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	rec := getRiffPresets(t, ops, "mysess")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Roles []string `json:"roles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if want := []string{"session", "worker", "review", "fast"}; !reflect.DeepEqual(got.Roles, want) {
		t.Errorf("roles = %v, want %v", got.Roles, want)
	}
	if strings.Contains(rec.Body.String(), `"tiers"`) {
		t.Errorf("body still carries the retired tiers field: %s", rec.Body.String())
	}
}

// TestRiffPresetsRolesEmptyWithoutGig: gig missing or failing yields roles: []
// (present, empty) so the dialog hides the field.
func TestRiffPresetsRolesEmptyWithoutGig(t *testing.T) {
	cases := map[string]func(t *testing.T){
		"gig absent": func(t *testing.T) { t.Setenv("PATH", t.TempDir()) },
		"gig fails":  func(t *testing.T) { stubGig(t, testutil.GigStub{RoleLsExit: 1}) },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			repo := gitRepoDir(t)
			setup(t)
			ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
			rec := getRiffPresets(t, ops, "mysess")
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"roles":[]`) {
				t.Errorf("body should carry roles:[]; got %s", rec.Body.String())
			}
		})
	}
}

// TestRiffPresetsBuiltinsOnly: with no user config the endpoint returns the
// three built-ins in canonical order — the list is never empty. A gitRepoDir
// is also a repo gig knows nothing about, so roles is [] when gig lists none.
func TestRiffPresetsBuiltinsOnly(t *testing.T) {
	repo := gitRepoDir(t) // no fab config → non-fab project
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
	rec := getRiffPresets(t, ops, "mysess")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Presets []riffPresetSummary `json:"riff_presets"`
		Roles   []string            `json:"roles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	wantNames := []string{"discuss", "incognito", "blank"}
	if len(got.Presets) != len(wantNames) {
		t.Fatalf("presets = %v, want the 3 built-ins", got.Presets)
	}
	for i, want := range wantNames {
		if got.Presets[i].Name != want {
			t.Errorf("presets[%d].Name = %q, want %q", i, got.Presets[i].Name, want)
		}
	}
	if got.Roles == nil {
		t.Error("roles should be [] (non-nil), not null, when gig lists none")
	}
}

// TestRiffPresetsNonRepoCwd: a non-repo cwd is a 400 whose message names the cwd.
func TestRiffPresetsNonRepoCwd(t *testing.T) {
	nonRepo := t.TempDir()
	ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(nonRepo)}
	rec := getRiffPresets(t, ops, "mysess")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), nonRepo) {
		t.Errorf("400 body should name the non-repo cwd %q; got %s", nonRepo, rec.Body.String())
	}
}

// agent_preset on POST /api/riff: an explicit pick is charset-checked, then
// checked against fab's list in the session's repo (or "none") BEFORE the
// engine runs, and a valid one reaches riff.Options.AgentPreset.
func TestRiffSpawnAgentPreset(t *testing.T) {
	t.Run("valid pick reaches the engine, membership read in the repo root", func(t *testing.T) {
		repo := gitRepoDir(t)
		stubForkHead(t, testForkHead, nil)
		dirs := stubAgentPresets(t, testAgentPresets, nil)
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
		engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-x", WindowID: "@1"}}
		rec := postRiff(t, ops, engine, `{"session":"s","agent_preset":"codex-review"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if engine.gotOpts.AgentPreset != "codex-review" {
			t.Errorf("Options.AgentPreset = %q, want codex-review", engine.gotOpts.AgentPreset)
		}
		if len(dirs()) != 1 || dirs()[0] != repo {
			t.Errorf("membership read in %v, want the repo root %q", dirs(), repo)
		}
	})

	t.Run("none is accepted", func(t *testing.T) {
		repo := gitRepoDir(t)
		stubForkHead(t, testForkHead, nil)
		stubAgentPresets(t, testAgentPresets, nil)
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
		engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-x", WindowID: "@1"}}
		if rec := postRiff(t, ops, engine, `{"session":"s","agent_preset":"none"}`); rec.Code != http.StatusOK || engine.gotOpts.AgentPreset != "none" {
			t.Fatalf("status %d preset %q, want 200 and none", rec.Code, engine.gotOpts.AgentPreset)
		}
	})

	t.Run("absent pick sends nothing and never consults fab", func(t *testing.T) {
		repo := gitRepoDir(t)
		stubForkHead(t, testForkHead, nil)
		dirs := stubAgentPresets(t, testAgentPresets, nil)
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
		engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-x", WindowID: "@1"}}
		if rec := postRiff(t, ops, engine, `{"session":"s"}`); rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if engine.gotOpts.AgentPreset != "" || len(dirs()) != 0 {
			t.Errorf("preset %q, fab reads %v; want none", engine.gotOpts.AgentPreset, dirs())
		}
	})

	t.Run("gig unable to list: the pick is accepted unchecked and the engine runs", func(t *testing.T) {
		repo := gitRepoDir(t)
		stubForkHead(t, testForkHead, nil)
		stubAgentPresets(t, nil, errors.New("gig preset ls failed"))
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
		engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-x", WindowID: "@1"}}
		if rec := postRiff(t, ops, engine, `{"session":"s","agent_preset":"claude-codex"}`); rec.Code != http.StatusOK || engine.gotOpts.AgentPreset != "claude-codex" {
			t.Fatalf("status %d preset %q, want 200 and claude-codex", rec.Code, engine.gotOpts.AgentPreset)
		}
	})

	t.Run("unknown pick names the known gig presets", func(t *testing.T) {
		repo := gitRepoDir(t)
		stubAgentPresets(t, []riff.GigPreset{{Name: "claude"}, {Name: "claude-codex"}}, nil)
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
		engine := &mockRiffEngine{}
		rec := postRiff(t, ops, engine, `{"session":"s","agent_preset":"nope"}`)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "claude, claude-codex") || engine.called {
			t.Fatalf("status %d body %s called=%v, want 400 naming the known presets", rec.Code, rec.Body.String(), engine.called)
		}
	})

	rejects := []struct {
		name    string
		presets []riff.GigPreset
		err     error
		body    string
		wantMsg string
		fabRuns int
	}{
		{"bad charset (no fab read)", testAgentPresets, nil, `{"session":"s","agent_preset":"a;b"}`, "alphanumeric", 0},
		{"leading hyphen (no fab read)", testAgentPresets, nil, `{"session":"s","agent_preset":"--x"}`, "must not start with a hyphen", 0},
		{"unknown", testAgentPresets, nil, `{"session":"s","agent_preset":"bogus"}`, "unknown agent preset", 1},
	}
	for _, tc := range rejects {
		t.Run("400 "+tc.name+": nothing created", func(t *testing.T) {
			repo := gitRepoDir(t)
			dirs := stubAgentPresets(t, tc.presets, tc.err)
			ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
			engine := &mockRiffEngine{}
			rec := postRiff(t, ops, engine, tc.body)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.wantMsg) {
				t.Fatalf("status %d body %s, want 400 containing %q", rec.Code, rec.Body.String(), tc.wantMsg)
			}
			if engine.called {
				t.Error("the engine ran on a 400 — a worktree/window would have been created")
			}
			if len(dirs()) != tc.fabRuns {
				t.Errorf("fab consulted %d times, want %d", len(dirs()), tc.fabRuns)
			}
		})
	}
}

// GET /api/riff/presets carries the dialog's agent-preset data: the repo-scoped
// list (omitted when fab cannot list presets) and the pick the ladder would make
// with no explicit pick.
func TestRiffPresetsAgentPresetFields(t *testing.T) {
	decode := func(t *testing.T, rec *httptest.ResponseRecorder) map[string]json.RawMessage {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		var keys map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &keys); err != nil {
			t.Fatal(err)
		}
		return keys
	}

	t.Run("workspace default and the repo-scoped list", func(t *testing.T) {
		repo := gitRepoDir(t)
		dirs := stubAgentPresets(t, testAgentPresets, nil)
		ops := &mockTmuxOps{
			listWindowsResult:  windowsWithActivePaneCwd(repo),
			agentPresetOptions: map[string]string{"server:work": "claude"},
		}
		keys := decode(t, getRiffPresets(t, ops, "proj"))
		if got := string(keys["agent_preset_inherited"]); got != `{"from":"workspace","name":"claude"}` {
			t.Errorf("agent_preset_inherited = %s", got)
		}
		var presets []riff.GigPreset
		if err := json.Unmarshal(keys["agent_presets"], &presets); err != nil || len(presets) != 2 || presets[0].Name != "claude" {
			t.Errorf("agent_presets = %s (%v)", keys["agent_presets"], err)
		}
		if len(dirs()) != 1 || dirs()[0] != repo {
			t.Errorf("list read in %v, want the repo root %q", dirs(), repo)
		}
	})

	t.Run("group beats workspace", func(t *testing.T) {
		repo := gitRepoDir(t)
		stubAgentPresets(t, testAgentPresets, nil)
		ops := &mockTmuxOps{
			listWindowsResult:  windowsWithActivePaneCwd(repo),
			agentPresetOptions: map[string]string{"server:work": "claude", "session:work/proj": "codex-review"},
		}
		keys := decode(t, getRiffPresets(t, ops, "proj"))
		if got := string(keys["agent_preset_inherited"]); got != `{"from":"group","name":"codex-review"}` {
			t.Errorf("agent_preset_inherited = %s", got)
		}
	})

	t.Run("nothing set and gig unable to list: both keys omitted", func(t *testing.T) {
		repo := gitRepoDir(t)
		stubAgentPresets(t, nil, errors.New("gig preset ls failed"))
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
		keys := decode(t, getRiffPresets(t, ops, "proj"))
		for _, k := range []string{"agent_presets", "agent_preset_inherited"} {
			if _, ok := keys[k]; ok {
				t.Errorf("key %s present, want it omitted: %s", k, keys[k])
			}
		}
	})

	t.Run("garbage option is not offered as inherited", func(t *testing.T) {
		repo := gitRepoDir(t)
		stubAgentPresets(t, testAgentPresets, nil)
		ops := &mockTmuxOps{
			listWindowsResult:  windowsWithActivePaneCwd(repo),
			agentPresetOptions: map[string]string{"session:work/proj": "a;b"},
		}
		keys := decode(t, getRiffPresets(t, ops, "proj"))
		if _, ok := keys["agent_preset_inherited"]; ok {
			t.Errorf("garbage option surfaced as inherited: %s", keys["agent_preset_inherited"])
		}
	})
}

func TestRiffSpawnShellKindAndDetached(t *testing.T) {
	t.Run("shell kind + detached forwarded", func(t *testing.T) {
		repo := gitRepoDir(t)
		stubForkHead(t, testForkHead, nil)
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
		engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "riff-wt", WindowID: "@9"}}
		rec := postRiff(t, ops, engine, `{"session":"s","where":"worktree","kind":"shell","detached":true}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if engine.gotOpts.Kind != riff.SpawnKindShell {
			t.Errorf("Kind = %q, want shell", engine.gotOpts.Kind)
		}
		if !engine.gotOpts.Detached {
			t.Error("Detached = false, want true")
		}
	})

	t.Run("unknown kind rejected 400 before tmux", func(t *testing.T) {
		ops := &mockTmuxOps{listWindowsErr: errors.New("should not call tmux")}
		engine := &mockRiffEngine{}
		rec := postRiff(t, ops, engine, `{"session":"s","kind":"invalid"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if engine.called {
			t.Error("engine.Spawn called on invalid kind")
		}
	})

	for _, body := range []string{
		`{"session":"s","kind":"shell","task":"hi"}`,
		`{"session":"s","kind":"shell","riff_preset":"discuss"}`,
		`{"session":"s","kind":"shell","preset":"discuss"}`,
		`{"session":"s","kind":"shell","role":"review"}`,
		`{"session":"s","kind":"shell","agent_preset":"claude"}`,
	} {
		t.Run("shell kind rejects agent field: "+body, func(t *testing.T) {
			ops := &mockTmuxOps{listWindowsErr: errors.New("should not call tmux")}
			engine := &mockRiffEngine{}
			rec := postRiff(t, ops, engine, body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
			}
			if engine.called {
				t.Error("engine.Spawn called when shell combined with agent field")
			}
		})
	}
}

func TestHandleRiffSpawn_DaemonRefusedWith403(t *testing.T) {
	ops := &mockTmuxOps{listWindowsErr: errors.New("ListWindows must not be called")}
	engine := &mockRiffEngine{}
	router := newTestRouterWithRiff(t, &mockSessionFetcher{}, ops, engine)

	req := httptest.NewRequest(http.MethodPost, "/api/riff?server=rk-daemon", strings.NewReader(`{"session":"rk-daemon","task":"test"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "system workspace") {
		t.Errorf("body = %s, want system workspace message", rec.Body.String())
	}
	if engine.called {
		t.Error("engine.Spawn called for rk-daemon")
	}
}

func TestHandleRiffSpawn_WorktreeOptionsAndValidation(t *testing.T) {
	t.Run("forwards base/fetch/branch/noUpstream/noInit and supports kind=shell", func(t *testing.T) {
		repo := gitRepoDir(t)
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
		engine := &mockRiffEngine{result: riff.Result{Server: "work", Session: "s", WindowName: "w", WindowID: "@8"}}

		rec := postRiff(t, ops, engine, `{"session":"s","kind":"shell","where":"worktree","worktreeBase":"origin/main","worktreeFetch":true,"worktreeBranch":"feat/foo","worktreeNoInit":true}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		got := engine.gotOpts
		if got.Kind != riff.SpawnKindShell || got.WorktreeBase != "origin/main" || !got.WorktreeFetch ||
			!got.WorktreeNoUpstream || got.WorktreeBranch != "feat/foo" || !got.WorktreeNoInit {
			t.Errorf("gotOpts = %+v", got)
		}
	})

	t.Run("forwards pr and temp modes", func(t *testing.T) {
		repo := gitRepoDir(t)
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}

		e1 := &mockRiffEngine{result: riff.Result{WindowID: "@1"}}
		rec := postRiff(t, ops, e1, `{"session":"s","worktreePr":"1421","worktreeNoInit":true}`)
		if rec.Code != http.StatusOK || e1.gotOpts.WorktreePR != "1421" || !e1.gotOpts.WorktreeNoInit {
			t.Fatalf("pr spawn: code=%d opts=%+v body=%s", rec.Code, e1.gotOpts, rec.Body.String())
		}

		e2 := &mockRiffEngine{result: riff.Result{WindowID: "@2"}}
		rec = postRiff(t, ops, e2, `{"session":"s","worktreeTemp":"v3.26.0","worktreeInit":true,"worktreeFetch":true}`)
		if rec.Code != http.StatusOK || e2.gotOpts.WorktreeTemp != "v3.26.0" || !e2.gotOpts.WorktreeInit || !e2.gotOpts.WorktreeFetch {
			t.Fatalf("temp spawn: code=%d opts=%+v body=%s", rec.Code, e2.gotOpts, rec.Body.String())
		}
	})

	t.Run("rejects invalid/conflicting flags with 400 before subprocess", func(t *testing.T) {
		for _, body := range []string{
			`{"session":"s","worktreeBase":"--exec=evil"}`,
			`{"session":"s","worktreePr":"12;rm -rf /"}`,
			`{"session":"s","worktreeBase":"origin/main","checkoutBranch":"feat/a"}`,
			`{"session":"s","worktreePr":"123","worktreeTemp":"v1.0"}`,
			`{"session":"s","worktreeTemp":"v1.0","worktreeNoInit":true}`,
			`{"session":"s","worktreeBase":"origin/main","worktreeInit":true}`,
			`{"session":"s","worktreePr":"123","worktreeFetch":true}`,
			`{"session":"s","checkoutBranch":"feat/a","worktreeFetch":true}`,
			`{"session":"s","where":"checkout","worktreeBase":"origin/main"}`,
			`{"session":"s","where":"worktree","cwd":"/tmp/somewhere"}`,
		} {
			ops := &mockTmuxOps{listWindowsErr: errors.New("should not call tmux")}
			engine := &mockRiffEngine{}
			rec := postRiff(t, ops, engine, body)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("%s: status = %d, want 400; body=%s", body, rec.Code, rec.Body.String())
			}
			if engine.called {
				t.Errorf("%s: engine.Spawn called on invalid input", body)
			}
		}
	})

	t.Run("checkout cwd reuse validates against live repo worktrees", func(t *testing.T) {
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git not installed")
		}
		home := t.TempDir()
		t.Setenv("HOME", home)
		mainRepo := filepath.Join(home, "proj")
		if err := os.MkdirAll(mainRepo, 0o755); err != nil {
			t.Fatal(err)
		}
		runGit(t, mainRepo, "init", "-b", "main")
		runGit(t, mainRepo, "commit", "--allow-empty", "-m", "init")
		wtPath := filepath.Join(home, "calm-badger")
		runGit(t, mainRepo, "worktree", "add", "-b", "feat/a", wtPath)
		otherDir := filepath.Join(home, "unrelated")
		if err := os.MkdirAll(otherDir, 0o755); err != nil {
			t.Fatal(err)
		}

		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(mainRepo)}

		// Valid worktree cwd passes and roots RepoRoot at wtPath.
		e1 := &mockRiffEngine{result: riff.Result{WindowID: "@5"}}
		bodyOK, _ := json.Marshal(map[string]any{"session": "s", "where": "checkout", "cwd": wtPath})
		rec := postRiff(t, ops, e1, string(bodyOK))
		if rec.Code != http.StatusOK {
			t.Fatalf("valid wt cwd: code=%d body=%s", rec.Code, rec.Body.String())
		}
		if e1.gotOpts.Where != "checkout" || e1.gotOpts.RepoRoot != wtPath {
			t.Errorf("gotOpts = %+v, want checkout at %s", e1.gotOpts, wtPath)
		}

		// Non-worktree cwd inside $HOME is rejected with 400.
		e2 := &mockRiffEngine{}
		bodyBad, _ := json.Marshal(map[string]any{"session": "s", "where": "checkout", "cwd": otherDir})
		rec = postRiff(t, ops, e2, string(bodyBad))
		if rec.Code != http.StatusBadRequest || e2.called {
			t.Errorf("non-wt cwd: code=%d called=%v body=%s", rec.Code, e2.called, rec.Body.String())
		}
	})
}

func TestHandleRiffSpawn_HeadCommitResolution(t *testing.T) {
	t.Run("default worktree and explicit HEAD pin resolved commit SHA", func(t *testing.T) {
		repo := gitRepoDir(t)
		gotDir := stubForkHead(t, testForkHead, nil)
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}

		e1 := &mockRiffEngine{result: riff.Result{WindowID: "@1"}}
		rec := postRiff(t, ops, e1, `{"session":"s","where":"worktree"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("default worktree: status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if *gotDir != repo || e1.gotOpts.WorktreeBase != testForkHead {
			t.Errorf("default worktree: gotDir=%q WorktreeBase=%q, want dir=%q sha=%q", *gotDir, e1.gotOpts.WorktreeBase, repo, testForkHead)
		}

		*gotDir = ""
		e2 := &mockRiffEngine{result: riff.Result{WindowID: "@2"}}
		rec = postRiff(t, ops, e2, `{"session":"s","where":"worktree","worktreeBase":"HEAD","worktreeBranch":"feat/from-head","worktreeNoInit":true}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("explicit HEAD: status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if *gotDir != repo || e2.gotOpts.WorktreeBase != testForkHead || e2.gotOpts.WorktreeBranch != "feat/from-head" || !e2.gotOpts.WorktreeNoInit {
			t.Errorf("explicit HEAD: gotDir=%q opts=%+v, want dir=%q sha=%q", *gotDir, e2.gotOpts, repo, testForkHead)
		}
	})

	t.Run("linked git worktree resolves its own HEAD SHA rather than main repo HEAD", func(t *testing.T) {
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git not installed")
		}
		baseDir := t.TempDir()
		mainRepo := filepath.Join(baseDir, "proj")
		if err := os.MkdirAll(mainRepo, 0o755); err != nil {
			t.Fatal(err)
		}
		runGit(t, mainRepo, "init", "-b", "main")
		runGit(t, mainRepo, "commit", "--allow-empty", "-m", "main commit")
		mainSHAOut, err := exec.Command("git", "-C", mainRepo, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		mainSHA := strings.TrimSpace(string(mainSHAOut))

		wtPath := filepath.Join(baseDir, "arctic-treefrog")
		runGit(t, mainRepo, "worktree", "add", "-b", "arctic-treefrog", wtPath)
		runGit(t, wtPath, "commit", "--allow-empty", "-m", "worktree commit")
		wtSHAOut, err := exec.Command("git", "-C", wtPath, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		wtSHA := strings.TrimSpace(string(wtSHAOut))
		if wtSHA == mainSHA {
			t.Fatalf("expected distinct SHAs for main (%s) and linked worktree (%s)", mainSHA, wtSHA)
		}

		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(wtPath)}
		engine := &mockRiffEngine{result: riff.Result{WindowID: "@9"}}
		rec := postRiff(t, ops, engine, `{"session":"s","where":"worktree"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if engine.gotOpts.WorktreeBase != wtSHA {
			t.Errorf("WorktreeBase = %q, want linked worktree SHA %q (main SHA is %q)", engine.gotOpts.WorktreeBase, wtSHA, mainSHA)
		}
	})

	t.Run("resolveHeadCommit failure returns 500 without spawning", func(t *testing.T) {
		repo := gitRepoDir(t)
		stubForkHead(t, "", errors.New("rev-parse HEAD failed"))
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}
		engine := &mockRiffEngine{}

		rec := postRiff(t, ops, engine, `{"session":"s","where":"worktree"}`)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500; body=%s", rec.Code, rec.Body.String())
		}
		if engine.called {
			t.Error("engine.Spawn called after resolveHeadCommit failed")
		}
	})

	t.Run("explicit start points and checkout mode skip resolveHeadCommit", func(t *testing.T) {
		repo := gitRepoDir(t)
		gotDir := stubForkHead(t, "", errors.New("must not be called"))
		ops := &mockTmuxOps{listWindowsResult: windowsWithActivePaneCwd(repo)}

		for _, body := range []string{
			`{"session":"s","where":"checkout"}`,
			`{"session":"s","where":"worktree","worktreeBase":"origin/main","worktreeFetch":true}`,
			`{"session":"s","where":"worktree","checkoutBranch":"feat/existing"}`,
			`{"session":"s","where":"worktree","worktreePr":"1421"}`,
			`{"session":"s","where":"worktree","worktreeTemp":"v3.26.0"}`,
		} {
			*gotDir = ""
			engine := &mockRiffEngine{result: riff.Result{WindowID: "@3"}}
			rec := postRiff(t, ops, engine, body)
			if rec.Code != http.StatusOK {
				t.Errorf("%s: status = %d, want 200; body=%s", body, rec.Code, rec.Body.String())
			}
			if *gotDir != "" {
				t.Errorf("%s: resolveHeadCommit was called with %q, want skipped", body, *gotDir)
			}
		}
	})
}

func TestHandleRiffSpawn_WindowIDTargeting(t *testing.T) {
	t.Run("windowId selects target window repoRoot over active window", func(t *testing.T) {
		repoActive := gitRepoDir(t)
		repoTarget := gitRepoDir(t)
		gotDir := stubForkHead(t, testForkHead, nil)
		ops := &mockTmuxOps{
			listWindowsResult: []tmux.WindowInfo{
				{
					Index:          0,
					WindowID:       "@1",
					Name:           "active",
					WorktreePath:   repoActive,
					IsActiveWindow: true,
					Panes:          []tmux.PaneInfo{{PaneID: "%1", PaneIndex: 0, Cwd: repoActive, IsActive: true}},
				},
				{
					Index:          1,
					WindowID:       "@2",
					Name:           "focused-split",
					WorktreePath:   repoTarget,
					IsActiveWindow: false,
					Panes:          []tmux.PaneInfo{{PaneID: "%2", PaneIndex: 0, Cwd: repoTarget, IsActive: true}},
				},
			},
		}
		engine := &mockRiffEngine{result: riff.Result{WindowID: "@5"}}

		rec := postRiff(t, ops, engine, `{"session":"s","windowId":"@2","where":"worktree"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if engine.gotOpts.RepoRoot != repoTarget || *gotDir != repoTarget {
			t.Errorf("RepoRoot=%q headDir=%q, want @2 repo %q", engine.gotOpts.RepoRoot, *gotDir, repoTarget)
		}

		// Unknown windowId falls back to IsActiveWindow.
		*gotDir = ""
		e2 := &mockRiffEngine{result: riff.Result{WindowID: "@6"}}
		rec = postRiff(t, ops, e2, `{"session":"s","windowId":"@99","where":"worktree"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("fallback status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if e2.gotOpts.RepoRoot != repoActive || *gotDir != repoActive {
			t.Errorf("fallback RepoRoot=%q headDir=%q, want active @1 repo %q", e2.gotOpts.RepoRoot, *gotDir, repoActive)
		}
	})

	t.Run("invalid windowId returns 400 before tmux or spawn", func(t *testing.T) {
		ops := &mockTmuxOps{listWindowsErr: errors.New("should not call tmux")}
		engine := &mockRiffEngine{}
		rec := postRiff(t, ops, engine, `{"session":"s","windowId":"bad-id"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
		}
		if engine.called {
			t.Error("engine.Spawn called on invalid windowId")
		}
	})
}
