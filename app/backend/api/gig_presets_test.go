package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"hexokit/internal/gigsettings"
	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

// gig_presets_test.go — the /api/gig/* Settings routes and the tab preset
// route, over a fake `gig` that REPLACES PATH (testutil.GigScriptOnPath) with
// $HOME at a temp dir, so no run touches the real ~/.config/gig.

const (
	gigLs = `{"schema":1,"result":[` +
		`{"name":"claude","source":"shipped","description":"All on Claude","default":false},` +
		`{"name":"claude-codex","source":"shipped","description":"Claude session, Codex workers","default":false},` +
		`{"name":"mine","source":"user","description":"My preset","extends":"claude","default":true}]}`
	gigRoleLs = `{"schema":1,"result":[{"name":"session","source":"shipped","by":[],"about":""},{"name":"review","source":"shipped","by":[],"about":""}]}`
	gigClis   = `{"schema":1,"result":[{"name":"claude","source":"shipped","can":{"run":true,"effort":["low","high"],"resume":true,"native":true}}]}`
	gigShow   = `{"schema":1,"result":{"name":"mine","source":"user","default":true,"editable":true,"description":"My preset","extends":"claude",` +
		`"roles":{"review":{"cli":"claude"}},"applies":{"review":{"effort":"xhigh"},"session":{"model":"opus"}},` +
		`"options":{"review":{"efforts":["high","xhigh"]},"session":{"efforts":[]}}}}`
	gigOK = gigShow
)

func gigListRules() []testutil.GigRule {
	return []testutil.GigRule{
		{Match: "preset ls --json", Stdout: gigLs},
		{Match: "role ls --json", Stdout: gigRoleLs},
		{Match: "clis --json", Stdout: gigClis},
	}
}

func gigRules(extra ...testutil.GigRule) []testutil.GigRule {
	return append(extra, gigListRules()...)
}

func gigRequest(t *testing.T, ops TmuxOps, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	router := newTestRouter(&mockSessionFetcher{}, ops)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func gigDoc(t *testing.T, rec *httptest.ResponseRecorder) gigsettings.Document {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var doc gigsettings.Document
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("body is not a list document: %v (%s)", err, rec.Body.String())
	}
	return doc
}

func gigWrite(t *testing.T, rec *httptest.ResponseRecorder, name string) gigsettings.WriteResult {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var doc gigsettings.WriteResult
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	for key := range fields {
		switch key {
		case "presets", "machine_default", "preset", "warnings":
		default:
			t.Errorf("unexpected key %s in %v", key, fields)
		}
	}
	if len(doc.Presets) != 3 || doc.MachineDefault != "mine" {
		t.Errorf("write list = %+v", doc)
	}
	if name == "" {
		if _, ok := fields["preset"]; ok {
			t.Errorf("unexpected preset in %s", rec.Body)
		}
	} else if doc.Preset == nil || doc.Preset.Name != name || !doc.Preset.Editable {
		t.Errorf("preset = %+v, want editable %q", doc.Preset, name)
	}
	return doc
}

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not an error: %s", rec.Body.String())
	}
	return body.Error
}

func gigLines(t *testing.T, log string) []string {
	t.Helper()
	var out []string
	for _, c := range testutil.ReadGigCalls(t, log) {
		out = append(out, strings.Join(c.Argv, " "))
	}
	return out
}

func hasGigCall(t *testing.T, log, prefix string) bool {
	t.Helper()
	for _, l := range gigLines(t, log) {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

func TestGigPresets_listReadsGigAndNamesTheMachineDefault(t *testing.T) {
	_, log := testutil.GigScriptOnPath(t, gigListRules())
	doc := gigDoc(t, gigRequest(t, &mockTmuxOps{}, http.MethodGet, "/api/gig/presets", ""))
	if !doc.Installed || doc.MachineDefault != "mine" || len(doc.Presets) != 3 || len(doc.Roles) != 2 || len(doc.CLIs) != 1 {
		t.Errorf("doc = %+v", doc)
	}
	if len(gigLines(t, log)) != 3 {
		t.Errorf("gig calls = %v, want ls, role ls, clis", gigLines(t, log))
	}
	// Every GET re-runs gig: no cache.
	gigRequest(t, &mockTmuxOps{}, http.MethodGet, "/api/gig/presets", "")
	if n := len(gigLines(t, log)); n != 6 {
		t.Errorf("after two GETs gig ran %d times, want 6", n)
	}
}

func TestGigPresets_listPreservesTheBuiltinMark(t *testing.T) {
	rules := gigListRules()
	rules[0].Stdout = testutil.GigPresetsWithBuiltin("house", "claude", "house")
	testutil.GigScriptOnPath(t, rules)
	rec := gigRequest(t, &mockTmuxOps{}, http.MethodGet, "/api/gig/presets", "")
	var doc struct {
		Presets []struct {
			Name    string `json:"name"`
			Builtin bool   `json:"builtin"`
		} `json:"presets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, decode = %v", rec.Code, rec.Body, err)
	}
	if len(doc.Presets) != 2 || doc.Presets[0].Builtin || doc.Presets[1].Name != "house" || !doc.Presets[1].Builtin {
		t.Errorf("presets = %+v, want only house marked built-in", doc.Presets)
	}
}

func TestGigPresets_gigMissingIsInstalledFalseWithoutExec(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	rec := gigRequest(t, &mockTmuxOps{}, http.MethodGet, "/api/gig/presets", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"installed":false}` {
		t.Errorf("got %d %s, want 200 {\"installed\":false}", rec.Code, rec.Body.String())
	}
}

func TestGigPresets_everyWriteWithGigMissingFailsWithoutExec(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for path, body := range map[string]string{
		"/api/gig/presets/put":       `{"name":"mine","preset":{"description":"d"}}`,
		"/api/gig/presets/duplicate": `{"from":"mine","to":"x","description":"d"}`,
		"/api/gig/presets/rename":    `{"from":"mine","to":"x"}`,
		"/api/gig/presets/delete":    `{"name":"mine"}`,
		"/api/gig/presets/use":       `{"name":"mine"}`,
	} {
		rec := gigRequest(t, &mockTmuxOps{}, http.MethodPost, path, body)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(errorOf(t, rec), "gig is not installed") {
			t.Errorf("%s = %d %s, want 503 naming the missing gig", path, rec.Code, rec.Body.String())
		}
	}
}

func TestGigPresets_showReturnsDefinitionAndApplies(t *testing.T) {
	testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "preset show mine --json", Stdout: gigShow}})
	rec := gigRequest(t, &mockTmuxOps{}, http.MethodGet, "/api/gig/presets/show?name=mine", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var def struct {
		Name     string `json:"name"`
		Editable bool   `json:"editable"`
		Options  map[string]struct {
			Efforts []string `json:"efforts"`
		} `json:"options"`
		Source      string                       `json:"source"`
		Description string                       `json:"description"`
		Extends     string                       `json:"extends"`
		Roles       map[string]map[string]string `json:"roles"`
		Applies     map[string]map[string]string `json:"applies"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &def); err != nil {
		t.Fatal(err)
	}
	if def.Name != "mine" || !def.Editable || !reflect.DeepEqual(def.Options["review"].Efforts, []string{"high", "xhigh"}) || def.Extends != "claude" || def.Roles["review"]["cli"] != "claude" {
		t.Errorf("definition = %+v", def)
	}
	if def.Applies["review"]["effort"] != "xhigh" || def.Applies["session"]["model"] != "opus" {
		t.Errorf("applies = %+v", def.Applies)
	}
}

func TestGigPresets_showRejectsABadNameWithoutExec(t *testing.T) {
	_, log := testutil.GigScriptOnPath(t, gigListRules())
	rec := gigRequest(t, &mockTmuxOps{}, http.MethodGet, "/api/gig/presets/show?name=a%20b", "")
	if rec.Code != http.StatusBadRequest || len(gigLines(t, log)) != 0 {
		t.Errorf("got %d, gig calls %v, want 400 and none", rec.Code, gigLines(t, log))
	}
}

func TestGigPresets_modelsAreASeparateCachedRead(t *testing.T) {
	_, log := testutil.GigScriptOnPath(t, []testutil.GigRule{testutil.GigCachedModels()})
	rec := gigRequest(t, &mockTmuxOps{}, http.MethodGet, "/api/gig/models", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var doc gigsettings.ModelsDocument
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil || len(doc.Models) != 1 || doc.Models[0].From != "cache" {
		t.Errorf("doc = %+v (%v)", doc, err)
	}
	if got := gigLines(t, log); !reflect.DeepEqual(got, []string{"models --json --cached"}) {
		t.Errorf("gig calls = %v, want only the cached read", got)
	}
}

func TestGigPresets_refreshModelsReturnsDiscoveryWarnings(t *testing.T) {
	_, log := testutil.GigScriptOnPath(t, []testutil.GigRule{testutil.GigRefreshedModels()})
	rec := gigRequest(t, &mockTmuxOps{}, http.MethodPost, "/api/gig/models/refresh", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var doc gigsettings.ModelsDocument
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil || len(doc.Models) != 1 ||
		doc.Models[0].From != "stale-cache" || doc.Models[0].FetchedAt != testutil.GigModelsFetchedAt ||
		!reflect.DeepEqual(doc.Warnings, []string{testutil.GigModelsWarning}) {
		t.Errorf("doc = %+v (%v)", doc, err)
	}
	if got := gigLines(t, log); !reflect.DeepEqual(got, []string{"models --json --refresh"}) {
		t.Errorf("gig calls = %v, want one refresh", got)
	}
}

// Refresh models also reloads the agent-CLI facts (a hand-edited CLI definition
// takes effect without a daemon restart) and leaves the response body as-is.
func TestGigPresets_refreshModelsAlsoRefreshesFacts(t *testing.T) {
	testutil.GigScriptOnPath(t, []testutil.GigRule{testutil.GigRefreshedModels()})
	s := &Server{
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		sessions: &mockSessionFetcher{},
		tmux:     &mockTmuxOps{},
		hostname: "test-host",
	}
	seedTestPorts(s)
	refreshed := 0
	s.SetGigFactsRefresher(func(context.Context) error { refreshed++; return nil })

	req := httptest.NewRequest(http.MethodPost, "/api/gig/models/refresh", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.buildRouter().ServeHTTP(rec, req)

	var doc gigsettings.ModelsDocument
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &doc) != nil || len(doc.Models) != 1 {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if refreshed != 1 {
		t.Errorf("facts refresher calls = %d, want 1", refreshed)
	}
}

func TestGigPresets_refreshModelsMapsGigFailure(t *testing.T) {
	const message = "no CLI answered"
	testutil.GigScriptOnPath(t, []testutil.GigRule{testutil.GigFailedRefresh(message)})
	rec := gigRequest(t, &mockTmuxOps{}, http.MethodPost, "/api/gig/models/refresh", "")
	if rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != `{"error":"no CLI answered"}` {
		t.Errorf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
}

func TestGigPresets_putSendsTheWholePresetAndReturnsTheFreshList(t *testing.T) {
	_, log := testutil.GigScriptOnPath(t, gigRules(testutil.GigRule{Match: "preset put mine --json", Stdout: gigOK}))
	body := `{"name":"mine","preset":{"description":"d","roles":{"review":{"cli":"codex"}}}}`
	gigWrite(t, gigRequest(t, &mockTmuxOps{}, http.MethodPost, "/api/gig/presets/put", body), "mine")
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) < 2 || strings.Join(calls[0].Argv, " ") != "preset put mine --json" {
		t.Fatalf("calls = %v", gigLines(t, log))
	}
	var sent, want map[string]any
	_ = json.Unmarshal([]byte(calls[0].Stdin), &sent)
	_ = json.Unmarshal([]byte(`{"description":"d","roles":{"review":{"cli":"codex"}}}`), &want)
	if !reflect.DeepEqual(sent, want) {
		t.Errorf("stdin = %s", calls[0].Stdin)
	}
	if !hasGigCall(t, log, "preset ls --json") {
		t.Errorf("no fresh list read after the write: %v", gigLines(t, log))
	}
}

func TestGigPresets_aRefusedWriteIs400WithGigsMessageVerbatim(t *testing.T) {
	msg := `roles.review.effort: CLI "codex" does not offer effort "bogus" (offers: low, medium, high, xhigh)`
	_, log := testutil.GigScriptOnPath(t, gigRules(testutil.GigRule{Match: "preset put", Stdout: `{"schema":1,"error":{"code":"operational","message":"roles.review.effort: CLI \"codex\" does not offer effort \"bogus\" (offers: low, medium, high, xhigh)","field":"roles.review.effort"}}`, Stderr: msg, Exit: 1}))
	rec := gigRequest(t, &mockTmuxOps{}, http.MethodPost, "/api/gig/presets/put",
		`{"name":"mine","preset":{"description":"d","roles":{"review":{"cli":"codex","effort":"bogus"}}}}`)
	if rec.Code != http.StatusBadRequest || errorOf(t, rec) != msg {
		t.Fatalf("got %d %s, want 400 with gig's message verbatim", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || !reflect.DeepEqual(body, map[string]string{"error": msg, "field": "roles.review.effort"}) {
		t.Errorf("body = %v (%v)", body, err)
	}

	if hasGigCall(t, log, "preset ls") {
		t.Errorf("a list was read after a refused write: %v", gigLines(t, log))
	}
}

func TestGigPresets_refusalWithoutFieldOmitsTheKey(t *testing.T) {
	const msg = "preset is read-only"
	testutil.GigScriptOnPath(t, gigRules(testutil.GigRule{Match: "preset put", Stdout: testutil.GigRefusal("operational", msg), Exit: 1}))
	rec := gigRequest(t, &mockTmuxOps{}, http.MethodPost, "/api/gig/presets/put", `{"name":"mine","preset":{"description":"d"}}`)
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusBadRequest || !reflect.DeepEqual(body, map[string]string{"error": msg}) {
		t.Errorf("got %d %s (%v)", rec.Code, rec.Body, err)
	}
}

func TestGigPresets_gigFailureClassesMapToStatuses(t *testing.T) {
	cases := []struct {
		name string
		rule testutil.GigRule
		want int
	}{
		{"usage error is a hexokit bug", testutil.GigRule{Match: "preset put", Stdout: testutil.GigRefusal("usage", "unknown flag"), Stderr: "unknown flag", Exit: 2}, http.StatusInternalServerError},
		{"non-JSON stdout", testutil.GigRule{Match: "preset put", Stdout: "<html>"}, http.StatusBadGateway},
		{"schema 2", testutil.GigRule{Match: "preset put", Stdout: `{"schema":2,"result":{}}`}, http.StatusBadGateway},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.GigScriptOnPath(t, gigRules(tc.rule))
			rec := gigRequest(t, &mockTmuxOps{}, http.MethodPost, "/api/gig/presets/put", `{"name":"mine","preset":{"description":"d"}}`)
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d (%s)", rec.Code, tc.want, rec.Body.String())
			}
			if tc.want == http.StatusInternalServerError && !strings.Contains(errorOf(t, rec), "unknown flag") {
				t.Errorf("body = %s, want gig's message", rec.Body.String())
			}
		})
	}
}

func TestGigPresets_validationIs400WithoutExec(t *testing.T) {
	cases := map[string]struct{ path, body string }{
		"put bad name":        {"/api/gig/presets/put", `{"name":"a b","preset":{"description":"d"}}`},
		"put reserved none":   {"/api/gig/presets/put", `{"name":"none","preset":{"description":"d"}}`},
		"put bad role":        {"/api/gig/presets/put", `{"name":"m","preset":{"roles":{"re view":{"cli":"codex"}}}}`},
		"put multiline model": {"/api/gig/presets/put", `{"name":"m","preset":{"roles":{"review":{"model":"a\nb"}}}}`},
		"put not json":        {"/api/gig/presets/put", `nope`},
		"duplicate bad to":    {"/api/gig/presets/duplicate", `{"from":"mine","to":"x y","description":"d"}`},
		"duplicate no desc":   {"/api/gig/presets/duplicate", `{"from":"mine","to":"x","description":"  "}`},
		"rename bad to":       {"/api/gig/presets/rename", `{"from":"mine","to":"--x"}`},
		"rename to none":      {"/api/gig/presets/rename", `{"from":"mine","to":"none"}`},
		"delete bad name":     {"/api/gig/presets/delete", `{"name":"a b"}`},
		"use bad name":        {"/api/gig/presets/use", `{"name":"a b"}`},
		"use reserved none":   {"/api/gig/presets/use", `{"name":"none"}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, log := testutil.GigScriptOnPath(t, gigRules(testutil.GigRule{Match: "preset", Stdout: gigOK}))
			ops := newGigBindingTmux()
			rec := gigRequest(t, ops, http.MethodPost, tc.path, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (%s)", rec.Code, rec.Body.String())
			}
			if n := len(gigLines(t, log)); n != 0 {
				t.Errorf("gig ran %d times: %v", n, gigLines(t, log))
			}
			if len(ops.agentPresetCalls) != 0 {
				t.Errorf("tmux written on a 400: %v", ops.agentPresetCalls)
			}
		})
	}
}

func TestGigPresets_duplicateRunsCpThenReadsFresh(t *testing.T) {
	const cp = "preset cp mine night --description Night --json"
	_, log := testutil.GigScriptOnPath(t, gigRules(testutil.GigRule{
		Match: cp, Stdout: strings.NewReplacer(`"name":"mine"`, `"name":"night"`, "My preset", "Night").Replace(gigShow),
	}))
	gigWrite(t, gigRequest(t, &mockTmuxOps{}, http.MethodPost, "/api/gig/presets/duplicate", `{"from":"mine","to":"night","description":"Night"}`), "night")
	if lines := gigLines(t, log); !reflect.DeepEqual(lines, []string{cp, "preset ls --json"}) {
		t.Errorf("calls = %v", lines)
	}
}

func TestGigPresets_useSetsAndClears(t *testing.T) {
	_, log := testutil.GigScriptOnPath(t, gigRules(
		testutil.GigRule{Match: "preset use claude --json", Stdout: `{"schema":1,"result":{"preset":"claude"}}`},
		testutil.GigRule{Match: "preset use --clear --json", Stdout: `{"schema":1,"result":{"preset":""}}`, Stderr: `warning: machine default "mine" cleared`},
	))
	gigWrite(t, gigRequest(t, &mockTmuxOps{}, http.MethodPost, "/api/gig/presets/use", `{"name":"claude"}`), "")
	doc := gigWrite(t, gigRequest(t, &mockTmuxOps{}, http.MethodPost, "/api/gig/presets/use", `{"name":null}`), "")
	if !reflect.DeepEqual(doc.Warnings, []string{`machine default "mine" cleared`}) {
		t.Errorf("warnings = %v", doc.Warnings)
	}
	if !hasGigCall(t, log, "preset use claude --json") || !hasGigCall(t, log, "preset use --clear --json") {
		t.Errorf("calls = %v", gigLines(t, log))
	}
}

// ---- rename / delete over workspace, group and tab bindings ----

// gigBindingTmux is a daemon covering two tmux servers: on "rk" the workspace
// option, group "dev" and the tab @4 of "dev" name `p` (the tab @5 names
// another preset; tab @9 of the unbound group "ops" names `p`); on "work" the
// group "api" names `p`. Window lists are per server/session.
type gigBindingTmux struct {
	*mockTmuxOps
	sessions   map[string][]tmux.SessionInfo
	windows    map[string][]tmux.WindowInfo // "server/session"
	listSrvErr error
	listWinErr error
}

func newGigBindingTmux() *gigBindingTmux {
	return &gigBindingTmux{
		mockTmuxOps: &mockTmuxOps{agentPresetOptions: map[string]string{"server:rk": "p"}},
		sessions: map[string][]tmux.SessionInfo{
			"rk":   {{Name: "dev", AgentPreset: "p"}, {Name: "ops"}},
			"work": {{Name: "api", AgentPreset: "p"}},
		},
		windows: map[string][]tmux.WindowInfo{
			"hexokit/dev":   {{WindowID: "@4", Name: "main", AgentPreset: "p"}, {WindowID: "@5", Name: "side", AgentPreset: "x"}},
			"hexokit/ops":   {{WindowID: "@9", Name: "ops", AgentPreset: "p"}},
			"work/api": {{WindowID: "@12", Name: "api"}},
		},
	}
}

func (g *gigBindingTmux) ListServers(context.Context) ([]string, error) {
	if g.listSrvErr != nil {
		return nil, g.listSrvErr
	}
	return []string{"rk", "work"}, nil
}

func (g *gigBindingTmux) ListSessions(_ context.Context, server string) ([]tmux.SessionInfo, error) {
	return g.sessions[server], nil
}

func (g *gigBindingTmux) ListWindows(_ context.Context, session, server string) ([]tmux.WindowInfo, error) {
	if g.listWinErr != nil {
		return nil, g.listWinErr
	}
	return g.windows[server+"/"+session], nil
}

func TestGigPresets_renameRepointsWorkspaceGroupAndTabs(t *testing.T) {
	_, log := testutil.GigScriptOnPath(t, gigRules(testutil.GigRule{Match: "preset mv p q --json", Stdout: strings.Replace(gigShow, `"name":"mine"`, `"name":"q"`, 1), Stderr: `warning: machine default "p" repointed to "q"`}))
	ops := newGigBindingTmux()
	rec := gigRequest(t, ops, http.MethodPost, "/api/gig/presets/rename", `{"from":"p","to":"q"}`)
	doc := gigWrite(t, rec, "q")
	if len(doc.Warnings) != 1 || !strings.Contains(doc.Warnings[0], `repointed to "q"`) {
		t.Errorf("warnings = %v, want gig's machine-default warning passed through", doc.Warnings)
	}
	want := []string{
		"set-server rk q",
		"set-session dev q rk",
		"set-window @4 q rk",
		"set-window @9 q rk",
		"set-session api q work",
	}
	if !reflect.DeepEqual(ops.agentPresetCalls, want) {
		t.Errorf("tmux calls = %v, want %v", ops.agentPresetCalls, want)
	}
	if !hasGigCall(t, log, "preset mv p q --json") {
		t.Errorf("gig calls = %v", gigLines(t, log))
	}
}

func TestGigPresets_deleteClearsWorkspaceGroupAndTabs(t *testing.T) {
	testutil.GigScriptOnPath(t, gigRules(testutil.GigRule{Match: "preset rm p --json", Stdout: `{"schema":1,"result":{"name":"p"}}`}))
	ops := newGigBindingTmux()
	gigWrite(t, gigRequest(t, ops, http.MethodPost, "/api/gig/presets/delete", `{"name":"p"}`), "")
	want := []string{
		"unset-server rk",
		"unset-session dev rk",
		"unset-window @4 rk",
		"unset-window @9 rk",
		"unset-session api work",
	}
	if !reflect.DeepEqual(ops.agentPresetCalls, want) {
		t.Errorf("tmux calls = %v, want %v", ops.agentPresetCalls, want)
	}
}

func TestGigPresets_aRefusedRenameOrDeleteTouchesNoTmuxOption(t *testing.T) {
	msg := `"claude" is a shipped preset and cannot be changed`
	for path, body := range map[string]string{
		"/api/gig/presets/rename": `{"from":"claude","to":"x"}`,
		"/api/gig/presets/delete": `{"name":"claude"}`,
	} {
		testutil.GigScriptOnPath(t, gigRules(testutil.GigRule{Match: "preset", Stdout: testutil.GigRefusal("operational", msg), Stderr: msg, Exit: 1}))
		ops := newGigBindingTmux()
		rec := gigRequest(t, ops, http.MethodPost, path, body)
		if rec.Code != http.StatusBadRequest || errorOf(t, rec) != msg {
			t.Errorf("%s = %d %s, want 400 with gig's message", path, rec.Code, rec.Body.String())
		}
		if len(ops.agentPresetCalls) != 0 {
			t.Errorf("%s touched tmux after a refusal: %v", path, ops.agentPresetCalls)
		}
	}
}

func TestGigPresets_aBindingListingFailureAbortsBeforeGigRuns(t *testing.T) {
	for name, mutate := range map[string]func(*gigBindingTmux){
		"servers": func(g *gigBindingTmux) { g.listSrvErr = os.ErrDeadlineExceeded },
		"windows": func(g *gigBindingTmux) { g.listWinErr = os.ErrDeadlineExceeded },
	} {
		t.Run(name, func(t *testing.T) {
			_, log := testutil.GigScriptOnPath(t, gigRules(testutil.GigRule{Match: "preset", Stdout: gigOK}))
			ops := newGigBindingTmux()
			mutate(ops)
			for _, path := range []string{"/api/gig/presets/rename", "/api/gig/presets/delete"} {
				body := `{"from":"p","to":"q"}`
				if strings.HasSuffix(path, "delete") {
					body = `{"name":"p"}`
				}
				rec := gigRequest(t, ops, http.MethodPost, path, body)
				if rec.Code != http.StatusBadGateway || !strings.Contains(errorOf(t, rec), "nothing was changed") {
					t.Errorf("%s = %d %s, want 502 saying nothing changed", path, rec.Code, rec.Body.String())
				}
			}
			if n := len(gigLines(t, log)); n != 0 {
				t.Errorf("gig ran despite the listing failure: %v", gigLines(t, log))
			}
			if len(ops.agentPresetCalls) != 0 {
				t.Errorf("tmux written: %v", ops.agentPresetCalls)
			}
		})
	}
}

func TestGigPresets_aTmuxFailureMidRepointIs502ListingLandedAndFailed(t *testing.T) {
	testutil.GigScriptOnPath(t, gigRules(testutil.GigRule{Match: "preset mv p q --json", Stdout: gigOK}))
	ops := newGigBindingTmux()
	ops.agentPresetErr = os.ErrPermission
	rec := gigRequest(t, ops, http.MethodPost, "/api/gig/presets/rename", `{"from":"p","to":"q"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (%s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Error  string   `json:"error"`
		Landed []string `json:"landed"`
		Failed string   `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Failed != "repoint workspace rk" || !reflect.DeepEqual(body.Landed, []string{"rename preset p to q"}) {
		t.Errorf("body = %+v, want landed [rename preset p to q] and failed workspace rk", body)
	}
}

// ---- POST /api/windows/{windowId}/agent-preset ----

func TestWindowAgentPreset_setThenClear(t *testing.T) {
	repo := gitRepoDir(t)
	home, log := testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "preset ls --json", Stdout: testutil.GigPresets("claude", "claude-codex")}})
	_ = home
	ops := &mockTmuxOps{resolveWindowSessionResult: "proj", listWindowsResult: windowsWithActivePaneCwd(repo)}

	rec := gigRequest(t, ops, http.MethodPost, "/api/windows/%403/agent-preset?server=rk", `{"agent_preset":"claude-codex"}`)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"ok":true}` {
		t.Fatalf("set: %d %s", rec.Code, rec.Body.String())
	}
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 1 || calls[0].Cwd != repo {
		t.Errorf("membership read = %+v, want one `preset ls` in the group's repo root %q", calls, repo)
	}
	for _, body := range []string{`{"agent_preset":null}`, `{"agent_preset":""}`, `{}`} {
		if rec := gigRequest(t, ops, http.MethodPost, "/api/windows/%403/agent-preset?server=rk", body); rec.Code != http.StatusOK {
			t.Fatalf("clear %s: %d %s", body, rec.Code, rec.Body.String())
		}
	}
	if n := len(testutil.ReadGigCalls(t, log)); n != 1 {
		t.Errorf("clearing consulted gig (%d calls total), want only the set to", n)
	}
	want := []string{"set-window @3 claude-codex rk", "unset-window @3 rk", "unset-window @3 rk", "unset-window @3 rk"}
	if !reflect.DeepEqual(ops.agentPresetCalls, want) {
		t.Errorf("tmux calls = %v, want %v", ops.agentPresetCalls, want)
	}
}

func TestWindowAgentPreset_noneIsAccepted(t *testing.T) {
	testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "preset ls --json", Stdout: testutil.GigPresets("claude")}})
	ops := &mockTmuxOps{}
	if rec := gigRequest(t, ops, http.MethodPost, "/api/windows/%403/agent-preset?server=rk", `{"agent_preset":"none"}`); rec.Code != http.StatusOK {
		t.Fatalf("none: %d %s", rec.Code, rec.Body.String())
	}
	if !reflect.DeepEqual(ops.agentPresetCalls, []string{"set-window @3 none rk"}) {
		t.Errorf("tmux calls = %v", ops.agentPresetCalls)
	}
}

func TestWindowAgentPreset_rejectsWithoutWriting(t *testing.T) {
	cases := []struct {
		name, path, body, wantMsg string
	}{
		{"bad charset", "/api/windows/%403/agent-preset", `{"agent_preset":"--x"}`, "must not start with a hyphen"},
		{"semicolon", "/api/windows/%403/agent-preset", `{"agent_preset":"a;b"}`, "alphanumeric"},
		{"unknown preset", "/api/windows/%403/agent-preset", `{"agent_preset":"nope"}`, `unknown agent preset "nope" (available: claude, claude-codex)`},
		{"bad window id", "/api/windows/abc/agent-preset", `{"agent_preset":"claude"}`, "Invalid window ID"},
		{"bad json", "/api/windows/%403/agent-preset", `nope`, "Invalid JSON body"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "preset ls --json", Stdout: testutil.GigPresets("claude", "claude-codex")}})
			ops := &mockTmuxOps{}
			rec := gigRequest(t, ops, http.MethodPost, tc.path, tc.body)
			body := strings.ReplaceAll(rec.Body.String(), `\"`, `"`)
			if rec.Code != http.StatusBadRequest || !strings.Contains(body, tc.wantMsg) {
				t.Fatalf("status %d body %s, want 400 containing %q", rec.Code, body, tc.wantMsg)
			}
			if len(ops.agentPresetCalls) != 0 {
				t.Errorf("tmux written on a 400: %v", ops.agentPresetCalls)
			}
		})
	}
}

func TestWindowAgentPreset_skipsMembershipWhenGigCannotList(t *testing.T) {
	testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "preset ls", Stderr: "boom", Exit: 1}})
	ops := &mockTmuxOps{}
	if rec := gigRequest(t, ops, http.MethodPost, "/api/windows/%403/agent-preset?server=rk", `{"agent_preset":"claude"}`); rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s, want 200 (stale-preset retry covers the spawn)", rec.Code, rec.Body.String())
	}
	if !reflect.DeepEqual(ops.agentPresetCalls, []string{"set-window @3 claude rk"}) {
		t.Errorf("tmux calls = %v", ops.agentPresetCalls)
	}
}

func TestWindowAgentPreset_tmuxFailureIs500(t *testing.T) {
	testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "preset ls --json", Stdout: testutil.GigPresets("claude")}})
	ops := &mockTmuxOps{agentPresetErr: os.ErrPermission}
	rec := gigRequest(t, ops, http.MethodPost, "/api/windows/%403/agent-preset?server=rk", `{"agent_preset":"claude"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}
