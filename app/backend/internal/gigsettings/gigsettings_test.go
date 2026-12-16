package gigsettings_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"hexokit/internal/gigsettings"
	"hexokit/internal/testutil"
)

const (
	lsJSON = `{"schema":1,"result":[` +
		`{"name":"claude","source":"shipped","description":"All on Claude","default":false,"session":{"cli":"claude","model":"opus","effort":"high"}},` +
		`{"name":"claude-codex","source":"shipped","description":"Claude session, Codex workers","extends":"claude","default":false,"session":null},` +
		`{"name":"mine","source":"user","description":"My preset","extends":"claude","default":true}],"warnings":[]}`
	roleLsJSON = `{"schema":1,"result":[` +
		`{"name":"session","source":"shipped","by":[],"about":"who you talk to"},` +
		`{"name":"worker","source":"shipped","by":[],"about":"who does the work"},` +
		`{"name":"review","source":"shipped","by":[],"about":"who checks the work"},` +
		`{"name":"fast","source":"shipped","by":[],"about":"who does the small stuff"},` +
		`{"name":"triage","source":"registered","by":["hexokit"],"about":"sorts incoming work"}]}`
	clisJSON = `{"schema":1,"result":[` +
		`{"name":"claude","source":"shipped","can":{"run":true,"effort":["low","medium","high"],"resume":true,"fork":true,"export":true,"import":true,"native":true}},` +
		`{"name":"kimi","source":"shipped","can":{"run":true,"resume":true,"fork":false,"export":true,"import":false,"native":false}}]}`
	showMineJSON = `{"schema":1,"result":{"name":"mine","source":"user","default":true,"editable":true,"description":"My preset",` +
		`"extends":"claude","roles":{"review":{"cli":"claude","effort":"high"}},` +
		`"applies":{"session":{"cli":"claude","model":"opus","effort":"high"},"worker":{"cli":"claude","model":"sonnet","effort":"high"},` +
		`"review":{"cli":"claude","model":"opus","effort":"high"},"fast":{"cli":"kimi","model":"k2","effort":""}},` +
		`"options":{"session":{"efforts":["high"]},"worker":{"efforts":["high"]},"review":{"efforts":["high","ultra"]},"fast":{"efforts":null}}},` +
		`"warnings":["triage: unknown CLI ghost"]}`
	modelsJSON = `{"schema":1,"result":[{"cli":"claude","discovery":"cli","from":"discovered","fetched_at":"2026-12-02T10:00:00Z",` +
		`"models":[{"id":"opus","label":"Opus","efforts":["low","high"],"default":true,"source":"discovered"}]}],"warnings":["codex: discovery timed out"]}`
	putOK = showMineJSON
)

func assertGigCalls(t *testing.T, log string, want ...string) {
	t.Helper()
	if got := argvLines(testutil.ReadGigCalls(t, log)); !reflect.DeepEqual(got, want) {
		t.Errorf("gig calls = %v, want %v", got, want)
	}
}

func listRules() []testutil.GigRule {
	return []testutil.GigRule{
		{Match: "preset ls --json", Stdout: lsJSON},
		{Match: "role ls --json", Stdout: roleLsJSON},
		{Match: "clis --json", Stdout: clisJSON},
	}
}

func argvLines(calls []testutil.GigCall) []string {
	out := make([]string, len(calls))
	for i, c := range calls {
		out[i] = strings.Join(c.Argv, " ")
	}
	return out
}

func indexOf(lines []string, prefix string) int {
	for i, l := range lines {
		if strings.HasPrefix(l, prefix) {
			return i
		}
	}
	return -1
}

func TestList_readsPresetsRolesAndClisFromHomeWithoutTmuxEnv(t *testing.T) {
	home, log := testutil.GigScriptOnPath(t, listRules())
	t.Setenv("TMUX", "/tmp/tmux-1000/default,1,0")
	t.Setenv("TMUX_PANE", "%7")

	doc, err := gigsettings.NewClient().List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if !doc.Installed || len(doc.Presets) != 3 || doc.MachineDefault != "mine" {
		t.Fatalf("doc = %+v, want installed, 3 presets, machine default mine", doc)
	}
	if doc.Presets[2].Name != "mine" || doc.Presets[2].Source != "user" || !doc.Presets[2].Default || doc.Presets[2].Extends != "claude" {
		t.Errorf("presets[2] = %+v", doc.Presets[2])
	}
	if doc.Presets[0].Session == nil || *doc.Presets[0].Session != (gigsettings.Applied{CLI: "claude", Model: "opus", Effort: "high"}) {
		t.Errorf("presets[0].Session = %+v, want claude/opus/high", doc.Presets[0].Session)
	}
	if doc.Presets[1].Session != nil || doc.Presets[2].Session != nil {
		t.Errorf("null/omitted session decoded non-nil: %+v, %+v", doc.Presets[1].Session, doc.Presets[2].Session)
	}
	if !doc.CLIs[0].Can.Fork || !doc.CLIs[0].Can.Export || !doc.CLIs[0].Can.Import {
		t.Errorf("claude can = %+v, want fork/export/import true", doc.CLIs[0].Can)
	}
	if doc.CLIs[1].Can.Fork || !doc.CLIs[1].Can.Export || doc.CLIs[1].Can.Import {
		t.Errorf("kimi can = %+v, want fork=false export=true import=false", doc.CLIs[1].Can)
	}
	if rawPreset, err := json.Marshal(doc.Presets[2]); err != nil || strings.Contains(string(rawPreset), `"session"`) {
		t.Errorf("nil Session must be omitted on marshal: %s, err=%v", rawPreset, err)
	}
	if len(doc.Roles) != 5 || doc.Roles[4].Name != "triage" || doc.Roles[4].Source != "registered" {
		t.Errorf("roles = %+v, want gig's order with the registered role last", doc.Roles)
	}
	if len(doc.CLIs) != 2 || !reflect.DeepEqual(doc.CLIs[0].Can.Effort, []string{"low", "medium", "high"}) || doc.CLIs[1].Can.Effort != nil {
		t.Errorf("clis = %+v", doc.CLIs)
	}

	calls := testutil.ReadGigCalls(t, log)
	got := argvLines(calls)
	for _, want := range []string{"preset ls --json", "role ls --json", "clis --json"} {
		if indexOf(got, want) < 0 {
			t.Errorf("gig calls = %v, missing %q", got, want)
		}
	}
	for _, c := range calls {
		if c.Cwd != home {
			t.Errorf("gig %v ran in %q, want $HOME %q", c.Argv, c.Cwd, home)
		}
		if _, ok := c.Env["TMUX"]; ok {
			t.Errorf("gig %v saw TMUX", c.Argv)
		}
		if _, ok := c.Env["TMUX_PANE"]; ok {
			t.Errorf("gig %v saw TMUX_PANE", c.Argv)
		}
	}
}

func TestList_noMachineDefaultIsEmpty(t *testing.T) {
	rules := listRules()
	rules[0].Stdout = strings.ReplaceAll(lsJSON, `"default":true`, `"default":false`)
	testutil.GigScriptOnPath(t, rules)
	doc, err := gigsettings.NewClient().List(context.Background())
	if err != nil || doc.MachineDefault != "" {
		t.Fatalf("doc.MachineDefault = %q, err = %v, want empty", doc.MachineDefault, err)
	}
}

func TestList_gigMissingIsNotInstalledWithoutExec(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	doc, err := gigsettings.NewClient().List(context.Background())
	if err != nil {
		t.Fatalf("List with gig missing: %v", err)
	}
	if doc.Installed {
		t.Fatal("Installed = true with no gig on PATH")
	}
	raw, _ := json.Marshal(doc)
	if string(raw) != `{"installed":false}` {
		t.Errorf("wire form = %s, want {\"installed\":false}", raw)
	}
}

func TestShow_returnsGigDefinitionInOneCall(t *testing.T) {
	home, log := testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "preset show mine --json", Stdout: showMineJSON}})
	def, err := gigsettings.NewClient().Show(context.Background(), "mine")
	if err != nil {
		t.Fatalf("Show: %v", err)
	}
	assertGigCalls(t, log, "preset show mine --json")
	if call := testutil.ReadGigCalls(t, log)[0]; call.Cwd != home {
		t.Errorf("gig ran in %q, want %q", call.Cwd, home)
	}
	if def.Name != "mine" || def.Source != "user" || !def.Editable || def.Description != "My preset" || def.Extends != "claude" {
		t.Errorf("definition = %+v", def)
	}
	if def.Roles["review"].Effort != "high" || len(def.Applies) != 4 || def.Applies["worker"].Model != "sonnet" {
		t.Errorf("roles = %+v, applies = %+v", def.Roles, def.Applies)
	}
	if len(def.Options) != 4 || !reflect.DeepEqual(def.Options["review"].Efforts, []string{"high", "ultra"}) ||
		!reflect.DeepEqual(def.Options["fast"].Efforts, []string{}) {
		t.Errorf("options = %+v", def.Options)
	}
	if _, ok := def.Applies["triage"]; ok {
		t.Errorf("unresolved role in applies: %+v", def.Applies)
	}
	if _, ok := def.Options["triage"]; ok {
		t.Errorf("unresolved role in options: %+v", def.Options)
	}
	if !reflect.DeepEqual(def.Warnings, []string{"triage: unknown CLI ghost"}) {
		t.Errorf("warnings = %v", def.Warnings)
	}
}

func TestShow_normalizesMissingMaps(t *testing.T) {
	testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "preset show mine --json", Stdout: `{"schema":1,"result":{"name":"mine","editable":true}}`}})
	def, err := gigsettings.NewClient().Show(context.Background(), "mine")
	if err != nil {
		t.Fatal(err)
	}
	if def.Roles == nil || def.Applies == nil || def.Options == nil {
		t.Errorf("definition = %+v, want empty maps", def)
	}
}

func TestModels_runsCachedWithTheOrdinaryTimeout(t *testing.T) {
	_, log := testutil.GigScriptOnPath(t, []testutil.GigRule{testutil.GigCachedModels()})
	doc, err := gigsettings.NewClient().Models(context.Background())
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if len(doc.Models) != 1 || doc.Models[0].CLI != "claude" || doc.Models[0].From != "cache" || len(doc.Models[0].Models) != 1 || doc.Models[0].Models[0].ID != "opus" {
		t.Fatalf("models = %+v", doc.Models)
	}
	assertGigCalls(t, log, "models --json --cached")
}

func TestModels_cachedReadUsesTheSettingsTimeout(t *testing.T) {
	testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "models", Hang: true}})
	c := gigsettings.NewClient()
	c.Timeout = 50 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := c.Models(ctx)
	var ue *gigsettings.UnavailableError
	if !errors.As(err, &ue) || ctx.Err() != nil {
		t.Fatalf("Models err = %v, parent err = %v; want the client timeout", err, ctx.Err())
	}
}

func TestRefreshModels_runsDiscoveryAndReturnsWarningsOrTheGigError(t *testing.T) {
	ctx := context.Background()
	_, log := testutil.GigScriptOnPath(t, []testutil.GigRule{testutil.GigRefreshedModels()})
	c := gigsettings.NewClient()
	doc, err := c.RefreshModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Models) != 1 || doc.Models[0].From != "stale-cache" || doc.Models[0].FetchedAt != testutil.GigModelsFetchedAt ||
		!reflect.DeepEqual(doc.Warnings, []string{testutil.GigModelsWarning}) {
		t.Errorf("refresh = %+v", doc)
	}
	assertGigCalls(t, log, "models --json --refresh")

	const message = "no CLI answered"
	testutil.GigScriptOnPath(t, []testutil.GigRule{testutil.GigFailedRefresh(message)})
	_, err = c.RefreshModels(ctx)
	var refused *gigsettings.RefusedError
	if !errors.As(err, &refused) || refused.Message != message {
		t.Errorf("refresh error = %v, want %q", err, message)
	}
}

func TestRefreshModels_usesItsOwnTimeout(t *testing.T) {
	testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "models --json --refresh", Hang: true}})
	c := gigsettings.NewClient()
	if c.RefreshTimeout != 15*time.Second {
		t.Fatalf("default refresh timeout = %v, want 15s", c.RefreshTimeout)
	}
	c.RefreshTimeout = 50 * time.Millisecond
	c.Timeout = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := c.RefreshModels(ctx)
	var ue *gigsettings.UnavailableError
	if !errors.As(err, &ue) || ctx.Err() != nil {
		t.Fatalf("RefreshModels err = %v, parent err = %v; want the refresh timeout", err, ctx.Err())
	}
}

func TestPut_stdinIsTheWholePresetThenAFreshListIsRead(t *testing.T) {
	rules := []testutil.GigRule{
		{Match: "preset put mine --json", Stdout: putOK, Stderr: "warning: put warning"},
		{Match: "preset ls --json", Stdout: lsJSON, Stderr: "warning: put warning\nwarning: list warning"},
	}
	home, log := testutil.GigScriptOnPath(t, rules)
	body := gigsettings.PresetBody{
		Description: "d",
		Extends:     "claude",
		Roles:       map[string]gigsettings.RoleSetting{"review": {CLI: "codex", Effort: "xhigh"}},
	}
	doc, err := gigsettings.NewClient().Put(context.Background(), "mine", body)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if len(doc.Presets) != 3 || doc.MachineDefault != "mine" || doc.Preset == nil ||
		doc.Preset.Name != "mine" || !doc.Preset.Editable || doc.Preset.Applies["worker"].Model != "sonnet" {
		t.Errorf("response = %+v, want the put document and refreshed rows", doc)
	}
	if want := []string{"triage: unknown CLI ghost", "put warning", "list warning"}; !reflect.DeepEqual(doc.Warnings, want) {
		t.Errorf("warnings = %v, want %v", doc.Warnings, want)
	}
	assertGigCalls(t, log, "preset put mine --json", "preset ls --json")
	calls := testutil.ReadGigCalls(t, log)
	var sent map[string]any
	if err := json.Unmarshal([]byte(calls[0].Stdin), &sent); err != nil {
		t.Fatalf("stdin is not JSON: %q", calls[0].Stdin)
	}
	want := map[string]any{"description": "d", "extends": "claude", "roles": map[string]any{"review": map[string]any{"cli": "codex", "effort": "xhigh"}}}
	if !reflect.DeepEqual(sent, want) {
		t.Errorf("stdin = %v, want %v", sent, want)
	}
	if calls[0].Cwd != home {
		t.Errorf("put ran in %q, want %q", calls[0].Cwd, home)
	}
}

func TestPut_descriptionOnlyPresetOmitsEmptyFields(t *testing.T) {
	rules := append([]testutil.GigRule{{Match: "preset put fresh --json", Stdout: putOK}}, listRules()...)
	_, log := testutil.GigScriptOnPath(t, rules)
	if _, err := gigsettings.NewClient().Put(context.Background(), "fresh", gigsettings.PresetBody{Description: "d"}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	for _, c := range testutil.ReadGigCalls(t, log) {
		if c.Argv[0] == "preset" && c.Argv[1] == "put" && c.Stdin != `{"description":"d"}` {
			t.Errorf("stdin = %q, want only the description", c.Stdin)
		}
	}
}

func TestPut_dropsRolesWithNoSetting(t *testing.T) {
	rules := append([]testutil.GigRule{{Match: "preset put mine --json", Stdout: putOK}}, listRules()...)
	_, log := testutil.GigScriptOnPath(t, rules)
	body := gigsettings.PresetBody{Description: "d", Roles: map[string]gigsettings.RoleSetting{"review": {}, "worker": {CLI: "codex"}}}
	if _, err := gigsettings.NewClient().Put(context.Background(), "mine", body); err != nil {
		t.Fatalf("Put: %v", err)
	}
	for _, c := range testutil.ReadGigCalls(t, log) {
		if c.Argv[0] == "preset" && c.Argv[1] == "put" && c.Stdin != `{"description":"d","roles":{"worker":{"cli":"codex"}}}` {
			t.Errorf("stdin = %q, want the empty review role dropped", c.Stdin)
		}
	}
}

func TestDuplicate_copiesWithDescriptionAndReadsOnlyPresetList(t *testing.T) {
	const cp = "preset cp claude-codex night --description Night shift --json"
	copied := strings.NewReplacer(`"name":"mine"`, `"name":"night"`, "My preset", "Night shift").Replace(showMineJSON)
	_, log := testutil.GigScriptOnPath(t, []testutil.GigRule{
		{Match: cp, Stdout: copied}, {Match: "preset ls --json", Stdout: lsJSON},
	})
	doc, err := gigsettings.NewClient().Duplicate(context.Background(), "claude-codex", "night", " Night shift ")
	if err != nil {
		t.Fatal(err)
	}
	assertGigCalls(t, log, cp, "preset ls --json")
	if got := testutil.ReadGigCalls(t, log)[0].Argv; !reflect.DeepEqual(got, []string{"preset", "cp", "claude-codex", "night", "--description", "Night shift", "--json"}) {
		t.Errorf("cp argv = %q", got)
	}
	if doc.Preset == nil || doc.Preset.Name != "night" || doc.Preset.Description != "Night shift" {
		t.Errorf("preset = %+v", doc.Preset)
	}
}

func TestDuplicate_refusalDoesNotRefresh(t *testing.T) {
	const cp = "preset cp mine night --description Night --json"
	_, log := testutil.GigScriptOnPath(t, []testutil.GigRule{
		{Match: cp, Stdout: testutil.GigRefusal("operational", "a preset named night already exists"), Exit: 1},
	})
	_, err := gigsettings.NewClient().Duplicate(context.Background(), "mine", "night", "Night")
	var refused *gigsettings.RefusedError
	var partial *gigsettings.PartialWriteError
	if !errors.As(err, &refused) || errors.As(err, &partial) {
		t.Errorf("Duplicate error = %v, want RefusedError", err)
	}
	assertGigCalls(t, log, cp)
}

func TestUse_setsAndClearsTheMachineDefaultAndPassesWarningsThrough(t *testing.T) {
	rules := append([]testutil.GigRule{
		{Match: "preset use mine --json", Stdout: `{"schema":1,"result":{"preset":"mine"},"warnings":["config.yaml was rewritten"]}`},
		{Match: "preset use --clear --json", Stdout: `{"schema":1,"result":{"preset":""}}`, Stderr: `warning: machine default "mine" cleared`},
	}, listRules()...)
	_, log := testutil.GigScriptOnPath(t, rules)
	c := gigsettings.NewClient()

	doc, err := c.Use(context.Background(), "mine")
	if err != nil {
		t.Fatalf("Use: %v", err)
	}
	if !reflect.DeepEqual(doc.Warnings, []string{"config.yaml was rewritten"}) {
		t.Errorf("warnings = %v", doc.Warnings)
	}
	doc, err = c.Use(context.Background(), "")
	if err != nil {
		t.Fatalf("Use clear: %v", err)
	}
	if !reflect.DeepEqual(doc.Warnings, []string{`machine default "mine" cleared`}) {
		t.Errorf("warnings = %v, want gig's stderr warning line", doc.Warnings)
	}
	if doc.Preset != nil {
		t.Errorf("Use returned a preset: %+v", doc.Preset)
	}
	assertGigCalls(t, log, "preset use mine --json", "preset ls --json", "preset use --clear --json", "preset ls --json")
}

// bindingsFake records the order of the tmux side relative to gig's log.
type bindingsFake struct {
	t       *testing.T
	log     string
	bound   []gigsettings.PresetBinding
	listErr error
	setErr  map[string]error
	events  []string
}

func (b *bindingsFake) gigRan(prefix string) bool {
	return indexOf(argvLines(testutil.ReadGigCalls(b.t, b.log)), prefix) >= 0
}

func (b *bindingsFake) List(context.Context) ([]gigsettings.PresetBinding, error) {
	b.events = append(b.events, "list")
	if b.gigRan("preset mv") || b.gigRan("preset rm") {
		b.t.Error("bindings were listed after gig already changed the preset")
	}
	return b.bound, b.listErr
}

func (b *bindingsFake) Set(_ context.Context, pb gigsettings.PresetBinding, name string) error {
	b.events = append(b.events, "set "+pb.Label()+" "+name)
	if !b.gigRan("preset mv") {
		b.t.Error("a binding was repointed before gig renamed the preset")
	}
	return b.setErr[pb.Label()]
}

func (b *bindingsFake) Clear(_ context.Context, pb gigsettings.PresetBinding) error {
	b.events = append(b.events, "clear "+pb.Label())
	if !b.gigRan("preset rm") {
		b.t.Error("a binding was cleared before gig removed the preset")
	}
	return b.setErr[pb.Label()]
}

var threeBindings = []gigsettings.PresetBinding{
	{Server: "rk", Preset: "p"},
	{Server: "rk", Session: "dev", Preset: "p"},
	{Server: "rk", WindowID: "@4", Preset: "p"},
	{Server: "rk", Session: "other", Preset: "unrelated"},
}

func TestRename_repointsWorkspaceGroupAndTabAfterGigMv(t *testing.T) {
	rules := append([]testutil.GigRule{{Match: "preset mv p q --json", Stdout: strings.Replace(showMineJSON, `"name":"mine"`, `"name":"q"`, 1)}}, listRules()...)
	_, log := testutil.GigScriptOnPath(t, rules)
	fake := &bindingsFake{t: t, log: log, bound: threeBindings}

	doc, err := gigsettings.NewClient().Rename(context.Background(), "p", "q", fake)
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if doc.Preset == nil || doc.Preset.Name != "q" || !doc.Preset.Editable {
		t.Errorf("rename preset = %+v", doc.Preset)
	}
	assertGigCalls(t, log, "preset mv p q --json", "preset ls --json")
	want := []string{"list", "set workspace rk q", "set group dev (rk) q", "set tab @4 (rk) q"}
	if !reflect.DeepEqual(fake.events, want) {
		t.Errorf("events = %v, want %v", fake.events, want)
	}
}

func TestRename_aGigRefusalStopsBeforeAnyTmuxWrite(t *testing.T) {
	msg := `"claude" is a shipped preset and cannot be renamed`
	rules := []testutil.GigRule{{Match: "preset mv", Stdout: testutil.GigRefusal("operational", msg), Stderr: msg, Exit: 1}}
	_, log := testutil.GigScriptOnPath(t, rules)
	fake := &bindingsFake{t: t, log: log, bound: threeBindings}

	_, err := gigsettings.NewClient().Rename(context.Background(), "claude", "x", fake)
	var re *gigsettings.RefusedError
	if !errors.As(err, &re) || re.Message != msg {
		t.Fatalf("err = %v, want *RefusedError carrying gig's message verbatim", err)
	}
	if !reflect.DeepEqual(fake.events, []string{"list"}) {
		t.Errorf("events = %v, want only the listing", fake.events)
	}
}

func TestRename_aBindingListingFailureAbortsBeforeGigRuns(t *testing.T) {
	_, log := testutil.GigScriptOnPath(t, append([]testutil.GigRule{{Match: "preset mv", Stdout: putOK}}, listRules()...))
	fake := &bindingsFake{t: t, log: log, listErr: errors.New("tmux exploded")}

	_, err := gigsettings.NewClient().Rename(context.Background(), "p", "q", fake)
	var be *gigsettings.BindingsError
	if !errors.As(err, &be) {
		t.Fatalf("err = %v, want *BindingsError", err)
	}
	if got := testutil.ReadGigCalls(t, log); len(got) != 0 {
		t.Errorf("gig was called %v despite the listing failure", argvLines(got))
	}
}

func TestRename_aTmuxFailureMidRepointReportsLandedAndFailed(t *testing.T) {
	rules := append([]testutil.GigRule{{Match: "preset mv p q --json", Stdout: putOK}}, listRules()...)
	_, log := testutil.GigScriptOnPath(t, rules)
	fake := &bindingsFake{t: t, log: log, bound: threeBindings, setErr: map[string]error{"group dev (rk)": errors.New("no such session")}}

	_, err := gigsettings.NewClient().Rename(context.Background(), "p", "q", fake)
	var pe *gigsettings.PartialWriteError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want *PartialWriteError", err)
	}
	if pe.Failed != "repoint group dev (rk)" || pe.Stderr != "no such session" {
		t.Errorf("failed = %q stderr = %q", pe.Failed, pe.Stderr)
	}
	if !reflect.DeepEqual(pe.Landed, []string{"rename preset p to q", "repoint workspace rk"}) {
		t.Errorf("landed = %v", pe.Landed)
	}
	if !strings.Contains(pe.Error(), "Already done: rename preset p to q; repoint workspace rk") {
		t.Errorf("message = %q", pe.Error())
	}
}

func TestDelete_clearsWorkspaceGroupAndTabAfterGigRm(t *testing.T) {
	rules := append([]testutil.GigRule{{Match: "preset rm p --json", Stdout: `{"schema":1,"result":{"name":"p"}}`, Stderr: `warning: machine default "p" cleared`}}, listRules()...)
	_, log := testutil.GigScriptOnPath(t, rules)
	fake := &bindingsFake{t: t, log: log, bound: threeBindings}

	doc, err := gigsettings.NewClient().Delete(context.Background(), "p", fake)
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !reflect.DeepEqual(doc.Warnings, []string{`machine default "p" cleared`}) {
		t.Errorf("warnings = %v, want gig's machine-default warning passed through", doc.Warnings)
	}
	if doc.Preset != nil {
		t.Errorf("Delete returned a preset: %+v", doc.Preset)
	}
	assertGigCalls(t, log, "preset rm p --json", "preset ls --json")
	want := []string{"list", "clear workspace rk", "clear group dev (rk)", "clear tab @4 (rk)"}
	if !reflect.DeepEqual(fake.events, want) {
		t.Errorf("events = %v, want %v", fake.events, want)
	}
}

func TestDelete_aGigRefusalClearsNothing(t *testing.T) {
	msg := `"claude" is a shipped preset and cannot be removed`
	_, log := testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "preset rm", Stdout: testutil.GigRefusal("operational", msg), Exit: 1}})
	fake := &bindingsFake{t: t, log: log, bound: threeBindings}
	_, err := gigsettings.NewClient().Delete(context.Background(), "claude", fake)
	var re *gigsettings.RefusedError
	if !errors.As(err, &re) || re.Message != msg {
		t.Fatalf("err = %v, want *RefusedError", err)
	}
	if !reflect.DeepEqual(fake.events, []string{"list"}) {
		t.Errorf("events = %v", fake.events)
	}
}

func TestErrors_areClassifiedByExitCodeAndEnvelope(t *testing.T) {
	refusal := `roles.review.effort: CLI "codex" does not offer effort "bogus" (offers: low, medium, high, xhigh)`
	cases := []struct {
		name  string
		rule  testutil.GigRule
		check func(error) bool
	}{
		{"exit 1 with an error envelope is a refusal", testutil.GigRule{Match: "preset put", Stdout: testutil.GigRefusal("operational", refusal), Stderr: refusal, Exit: 1},
			func(err error) bool {
				var re *gigsettings.RefusedError
				return errors.As(err, &re) && re.Message == refusal
			}},
		{"exit 2 is a usage error", testutil.GigRule{Match: "preset put", Stdout: testutil.GigRefusal("usage", "unknown flag"), Stderr: "unknown flag", Exit: 2},
			func(err error) bool {
				var ue *gigsettings.UsageError
				return errors.As(err, &ue) && ue.Message == "unknown flag"
			}},
		{"non-JSON stdout is unavailable", testutil.GigRule{Match: "preset put", Stdout: "not json"},
			func(err error) bool {
				var ue *gigsettings.UnavailableError
				return errors.As(err, &ue)
			}},
		{"schema 2 is unavailable", testutil.GigRule{Match: "preset put", Stdout: `{"schema":2,"result":{}}`},
			func(err error) bool {
				var ue *gigsettings.UnavailableError
				return errors.As(err, &ue) && strings.Contains(ue.Error(), "schema")
			}},
		{"exit 1 without an envelope is unavailable", testutil.GigRule{Match: "preset put", Stderr: "boom", Exit: 1},
			func(err error) bool {
				var ue *gigsettings.UnavailableError
				return errors.As(err, &ue) && strings.Contains(ue.Error(), "boom")
			}},
		{"a hang past the timeout is unavailable", testutil.GigRule{Match: "preset put", Hang: true},
			func(err error) bool {
				var ue *gigsettings.UnavailableError
				return errors.As(err, &ue) && strings.Contains(ue.Error(), "timed out")
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testutil.GigScriptOnPath(t, []testutil.GigRule{tc.rule})
			c := gigsettings.NewClient()
			c.Timeout = 400 * time.Millisecond
			_, err := c.Put(context.Background(), "mine", gigsettings.PresetBody{Description: "d"})
			if err == nil || !tc.check(err) {
				t.Fatalf("err = %#v", err)
			}
		})
	}
}

func TestWrites_withGigMissingFailWithErrNotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	c := gigsettings.NewClient()
	if _, err := c.Put(context.Background(), "mine", gigsettings.PresetBody{Description: "d"}); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Errorf("Put err = %v", err)
	}
	if _, err := c.Use(context.Background(), "mine"); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Errorf("Use err = %v", err)
	}
	if _, err := c.Show(context.Background(), "mine"); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Errorf("Show err = %v", err)
	}
	if _, err := c.Models(context.Background()); !errors.Is(err, gigsettings.ErrNotInstalled) {
		t.Errorf("Models err = %v", err)
	}
}

func TestValidation_refusesBeforeAnyExec(t *testing.T) {
	long := strings.Repeat("x", 129)
	good := gigsettings.PresetBody{Description: "d"}
	withRole := func(role string, s gigsettings.RoleSetting) gigsettings.PresetBody {
		return gigsettings.PresetBody{Description: "d", Roles: map[string]gigsettings.RoleSetting{role: s}}
	}
	c := gigsettings.NewClient()
	ctx := context.Background()
	noBindings := &bindingsFake{}

	cases := map[string]func() error{
		"put: space in name":     func() error { _, err := c.Put(ctx, "a b", good); return err },
		"put: leading dash name": func() error { _, err := c.Put(ctx, "--x", good); return err },
		"put: reserved none":     func() error { _, err := c.Put(ctx, "none", good); return err },
		"put: long name":         func() error { _, err := c.Put(ctx, strings.Repeat("a", 65), good); return err },
		"put: bad extends": func() error {
			_, err := c.Put(ctx, "m", gigsettings.PresetBody{Description: "d", Extends: "a b"})
			return err
		},
		"put: bad role key": func() error {
			_, err := c.Put(ctx, "m", withRole("re view", gigsettings.RoleSetting{CLI: "codex"}))
			return err
		},
		"put: bad cli": func() error {
			_, err := c.Put(ctx, "m", withRole("review", gigsettings.RoleSetting{CLI: "co dex"}))
			return err
		},
		"put: multiline model": func() error {
			_, err := c.Put(ctx, "m", withRole("review", gigsettings.RoleSetting{Model: "a\nb"}))
			return err
		},
		"put: long model": func() error {
			_, err := c.Put(ctx, "m", withRole("review", gigsettings.RoleSetting{Model: long}))
			return err
		},
		"put: control char effort": func() error {
			_, err := c.Put(ctx, "m", withRole("review", gigsettings.RoleSetting{Effort: "hi\x07"}))
			return err
		},
		"put: dash-led model": func() error {
			_, err := c.Put(ctx, "m", withRole("review", gigsettings.RoleSetting{Model: "-m"}))
			return err
		},
		"put: multiline description": func() error { _, err := c.Put(ctx, "m", gigsettings.PresetBody{Description: "a\nb"}); return err },
		"put: long description":      func() error { _, err := c.Put(ctx, "m", gigsettings.PresetBody{Description: long}); return err },
		"duplicate: bad from":        func() error { _, err := c.Duplicate(ctx, "a b", "x", "d"); return err },
		"duplicate: bad to":          func() error { _, err := c.Duplicate(ctx, "a", "x y", "d"); return err },
		"duplicate: none":            func() error { _, err := c.Duplicate(ctx, "a", "none", "d"); return err },
		"duplicate: description":     func() error { _, err := c.Duplicate(ctx, "a", "b", "line\none"); return err },
		"rename: bad to":             func() error { _, err := c.Rename(ctx, "a", "--x", noBindings); return err },
		"rename: none":               func() error { _, err := c.Rename(ctx, "a", "none", noBindings); return err },
		"rename: bad from":           func() error { _, err := c.Rename(ctx, "a b", "x", noBindings); return err },
		"delete: bad name":           func() error { _, err := c.Delete(ctx, "a b", noBindings); return err },
		"use: bad name":              func() error { _, err := c.Use(ctx, "a b"); return err },
		"use: none":                  func() error { _, err := c.Use(ctx, "none"); return err },
		"show: bad name":             func() error { _, err := c.Show(ctx, "a b"); return err },
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			_, log := testutil.GigScriptOnPath(t, append([]testutil.GigRule{{Match: "preset", Stdout: putOK}}, listRules()...))
			err := run()
			var ve *gigsettings.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("err = %#v, want *ValidationError", err)
			}
			if got := testutil.ReadGigCalls(t, log); len(got) != 0 {
				t.Errorf("gig was called (%v) despite the validation failure", argvLines(got))
			}
			if len(noBindings.events) != 0 {
				t.Errorf("bindings touched: %v", noBindings.events)
			}
		})
	}
}

// gig prints each warning both in the envelope and as a stderr `warning:` line.
func TestReads_reportAWarningGigPrintsTwiceOnlyOnce(t *testing.T) {
	testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "models --json --refresh", Stdout: modelsJSON, Stderr: "warning: codex: discovery timed out"}})
	doc, err := gigsettings.NewClient().RefreshModels(context.Background())
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if !reflect.DeepEqual(doc.Warnings, []string{"codex: discovery timed out"}) {
		t.Errorf("warnings = %v, want the one warning once", doc.Warnings)
	}
}

func TestRefusal_preservesOptionalField(t *testing.T) {
	for _, tc := range []struct {
		name  string
		exit  int
		field string
	}{
		{"nonzero exit", 1, "roles.review.effort"},
		{"zero exit", 0, "roles.review.effort"},
		{"no field", 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const message = "gig refused the write"
			body := map[string]string{"code": "operational", "message": message}
			if tc.field != "" {
				body["field"] = tc.field
			}
			raw, err := json.Marshal(map[string]any{"schema": 1, "error": body})
			if err != nil {
				t.Fatal(err)
			}
			_, log := testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "preset put mine --json", Stdout: string(raw), Exit: tc.exit}})
			_, err = gigsettings.NewClient().Put(context.Background(), "mine", gigsettings.PresetBody{Description: "d"})
			var refused *gigsettings.RefusedError
			if !errors.As(err, &refused) || refused.Message != message || refused.Field != tc.field {
				t.Errorf("refusal = %#v (%v), want message %q and field %q", refused, err, message, tc.field)
			}
			assertGigCalls(t, log, "preset put mine --json")
		})
	}
}
