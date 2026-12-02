package gigsettings_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"rk/internal/gigsettings"
	"rk/internal/testutil"
)

const (
	lsJSON = `{"schema":1,"result":[` +
		`{"name":"claude","source":"shipped","description":"All on Claude","default":false},` +
		`{"name":"claude-codex","source":"shipped","description":"Claude session, Codex workers","extends":"claude","default":false},` +
		`{"name":"mine","source":"user","description":"My preset","extends":"claude","default":true}],"warnings":[]}`
	roleLsJSON = `{"schema":1,"result":[` +
		`{"name":"session","source":"shipped","by":[],"about":"who you talk to"},` +
		`{"name":"worker","source":"shipped","by":[],"about":"who does the work"},` +
		`{"name":"review","source":"shipped","by":[],"about":"who checks the work"},` +
		`{"name":"quick","source":"shipped","by":[],"about":"who does the small stuff"},` +
		`{"name":"triage","source":"registered","by":["hexokit"],"about":"sorts incoming work"}]}`
	clisJSON = `{"schema":1,"result":[` +
		`{"name":"claude","source":"shipped","can":{"run":true,"effort":["low","medium","high"],"resume":true,"native":true}},` +
		`{"name":"kimi","source":"shipped","can":{"run":true,"resume":false,"native":false}}]}`
	showMineJSON = `{"schema":1,"result":{"name":"mine","source":"user","default":true,"description":"My preset",` +
		`"extends":"claude","roles":{"review":{"cli":"claude","effort":"high"}}}}`
	modelsJSON = `{"schema":1,"result":[{"cli":"claude","discovery":"cli","from":"discovered","fetched_at":"2026-12-02T10:00:00Z",` +
		`"models":[{"id":"opus","label":"Opus","efforts":["low","high"],"default":true,"source":"discovered"}]}],"warnings":["codex: discovery timed out"]}`
	putOK = `{"schema":1,"result":{"name":"mine"}}`
)

func whoJSON(role, cli, model, effort string) string {
	return testutil.GigResult(map[string]any{"role": role, "preset": "mine", "cli": cli, "model": model, "effort": effort})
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

func TestShow_returnsDefinitionAndWhatAppliesPerRole(t *testing.T) {
	rules := []testutil.GigRule{
		{Match: "preset show mine --json", Stdout: showMineJSON},
		{Match: "role ls --json", Stdout: roleLsJSON},
		{Match: "who session --preset mine --json", Stdout: whoJSON("session", "claude", "opus", "high")},
		{Match: "who worker --preset mine --json", Stdout: whoJSON("worker", "claude", "sonnet", "high")},
		{Match: "who review --preset mine --json", Stdout: whoJSON("review", "claude", "opus", "high")},
		{Match: "who quick --preset mine --json", Stdout: whoJSON("quick", "claude", "sonnet", "medium")},
		{Match: "who triage --preset mine --json", Stdout: whoJSON("triage", "claude", "sonnet", "high")},
	}
	home, log := testutil.GigScriptOnPath(t, rules)

	def, err := gigsettings.NewClient().Show(context.Background(), "mine")
	if err != nil {
		t.Fatalf("Show: %v", err)
	}
	if def.Name != "mine" || def.Source != "user" || def.Description != "My preset" || def.Extends != "claude" {
		t.Errorf("definition = %+v", def)
	}
	if got := def.Roles["review"]; got.CLI != "claude" || got.Effort != "high" || got.Model != "" {
		t.Errorf("roles.review = %+v", got)
	}
	if len(def.Applies) != 5 {
		t.Fatalf("applies = %+v, want one entry per listed role", def.Applies)
	}
	if a := def.Applies["worker"]; a.CLI != "claude" || a.Model != "sonnet" || a.Effort != "high" {
		t.Errorf("applies.worker = %+v", a)
	}
	if a := def.Applies["quick"]; a.Effort != "medium" {
		t.Errorf("applies.quick = %+v", a)
	}
	for _, c := range testutil.ReadGigCalls(t, log) {
		if c.Cwd != home {
			t.Errorf("gig %v ran in %q, want %q", c.Argv, c.Cwd, home)
		}
	}
}

func TestShow_aWhoFailureLeavesThatRoleUnresolved(t *testing.T) {
	rules := []testutil.GigRule{
		{Match: "preset show mine --json", Stdout: showMineJSON},
		{Match: "role ls --json", Stdout: roleLsJSON},
		{Match: "who worker --preset mine --json", Stdout: whoJSON("worker", "claude", "sonnet", "high")},
		{Match: "who", Stdout: testutil.GigRefusal("operational", `unknown CLI "ghost"`), Exit: 1},
	}
	testutil.GigScriptOnPath(t, rules)
	def, err := gigsettings.NewClient().Show(context.Background(), "mine")
	if err != nil {
		t.Fatalf("Show must survive a refused who: %v", err)
	}
	if _, ok := def.Applies["review"]; ok {
		t.Errorf("applies.review = %+v, want absent", def.Applies["review"])
	}
	if a := def.Applies["worker"]; a.Model != "sonnet" {
		t.Errorf("applies.worker = %+v", a)
	}
}

func TestModels_runsGigModelsWithoutRefreshAndKeepsWarnings(t *testing.T) {
	_, log := testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "models --json", Stdout: modelsJSON}})
	doc, err := gigsettings.NewClient().Models(context.Background())
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if len(doc.Models) != 1 || doc.Models[0].CLI != "claude" || len(doc.Models[0].Models) != 1 || doc.Models[0].Models[0].ID != "opus" {
		t.Errorf("models = %+v", doc.Models)
	}
	if !reflect.DeepEqual(doc.Models[0].Models[0].Efforts, []string{"low", "high"}) {
		t.Errorf("efforts = %v", doc.Models[0].Models[0].Efforts)
	}
	if len(doc.Warnings) != 1 || doc.Warnings[0] != "codex: discovery timed out" {
		t.Errorf("warnings = %v", doc.Warnings)
	}
	for _, line := range argvLines(testutil.ReadGigCalls(t, log)) {
		if strings.Contains(line, "--refresh") {
			t.Errorf("gig called with --refresh: %q", line)
		}
	}
}

func TestModels_slowDiscoveryTimesOutAsUnavailable(t *testing.T) {
	testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "models", Hang: true}})
	c := gigsettings.NewClient()
	c.ModelsTimeout = 300 * time.Millisecond
	start := time.Now()
	_, err := c.Models(context.Background())
	var ue *gigsettings.UnavailableError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %v, want *UnavailableError", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("timeout took %v", time.Since(start))
	}
}

func TestPut_stdinIsTheWholePresetThenAFreshListIsRead(t *testing.T) {
	rules := append([]testutil.GigRule{{Match: "preset put mine --json", Stdout: putOK}}, listRules()...)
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
	if !doc.Installed || doc.MachineDefault != "mine" {
		t.Errorf("response must be the fresh list, got %+v", doc)
	}
	calls := testutil.ReadGigCalls(t, log)
	lines := argvLines(calls)
	put := indexOf(lines, "preset put mine --json")
	ls := indexOf(lines, "preset ls --json")
	if put < 0 || ls < 0 || ls < put {
		t.Fatalf("calls = %v, want put before the fresh ls", lines)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(calls[put].Stdin), &sent); err != nil {
		t.Fatalf("stdin is not JSON: %q", calls[put].Stdin)
	}
	want := map[string]any{"description": "d", "extends": "claude", "roles": map[string]any{"review": map[string]any{"cli": "codex", "effort": "xhigh"}}}
	if !reflect.DeepEqual(sent, want) {
		t.Errorf("stdin = %v, want %v", sent, want)
	}
	if calls[put].Cwd != home {
		t.Errorf("put ran in %q, want %q", calls[put].Cwd, home)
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

func TestDuplicate_copiesThenPutsOnlyWhenTheDescriptionDiffers(t *testing.T) {
	cases := []struct {
		name        string
		description string
		wantPut     bool
	}{
		{"new description", "Night review", true},
		{"same description", "My preset", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rules := append([]testutil.GigRule{
				{Match: "preset cp mine night --json", Stdout: putOK},
				{Match: "preset show night --json", Stdout: strings.Replace(showMineJSON, `"name":"mine"`, `"name":"night"`, 1)},
				{Match: "preset put night --json", Stdout: putOK},
			}, listRules()...)
			_, log := testutil.GigScriptOnPath(t, rules)
			if _, err := gigsettings.NewClient().Duplicate(context.Background(), "mine", "night", tc.description); err != nil {
				t.Fatalf("Duplicate: %v", err)
			}
			calls := testutil.ReadGigCalls(t, log)
			lines := argvLines(calls)
			cp, put, ls := indexOf(lines, "preset cp mine night --json"), indexOf(lines, "preset put night --json"), indexOf(lines, "preset ls --json")
			if cp < 0 || ls < cp {
				t.Fatalf("calls = %v, want cp then a fresh ls", lines)
			}
			if (put >= 0) != tc.wantPut {
				t.Fatalf("calls = %v, put present = %v, want %v", lines, put >= 0, tc.wantPut)
			}
			if tc.wantPut {
				var sent map[string]any
				_ = json.Unmarshal([]byte(calls[put].Stdin), &sent)
				if sent["description"] != "Night review" || sent["extends"] != "claude" || sent["roles"] == nil {
					t.Errorf("put stdin = %q, want the copy's extends and roles with the new description", calls[put].Stdin)
				}
				if put < cp || put > ls {
					t.Errorf("calls = %v, want cp, put, then ls", lines)
				}
			}
		})
	}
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
	lines := argvLines(testutil.ReadGigCalls(t, log))
	if indexOf(lines, "preset use mine --json") < 0 || indexOf(lines, "preset use --clear --json") < 0 {
		t.Errorf("calls = %v", lines)
	}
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
	rules := append([]testutil.GigRule{{Match: "preset mv p q --json", Stdout: `{"schema":1,"result":{"name":"q"}}`}}, listRules()...)
	_, log := testutil.GigScriptOnPath(t, rules)
	fake := &bindingsFake{t: t, log: log, bound: threeBindings}

	doc, err := gigsettings.NewClient().Rename(context.Background(), "p", "q", fake)
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if !doc.Installed {
		t.Errorf("response must be the fresh list, got %+v", doc)
	}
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
	testutil.GigScriptOnPath(t, []testutil.GigRule{{Match: "models --json", Stdout: modelsJSON, Stderr: "warning: codex: discovery timed out"}})
	doc, err := gigsettings.NewClient().Models(context.Background())
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if !reflect.DeepEqual(doc.Warnings, []string{"codex: discovery timed out"}) {
		t.Errorf("warnings = %v, want the one warning once", doc.Warnings)
	}
}
