package fabsysconfig

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

const systemPath = "/home/u/.fab-kit/config.yaml"

// fakeFab is a scripted Runner: responses are keyed by the space-joined argv,
// every call is recorded, and an unscripted argv fails the test — so no test
// can reach the real binary or the developer's ~/.fab-kit/config.yaml.
type fakeFab struct {
	t       *testing.T
	show    string
	explain string
	stacks  map[string]string // key → `show <key> --origin --json` output
	failOn  string            // argv prefix that exits non-zero
	failMsg string
	setErr  string // stderr emitted by every successful set/unset
	mu      sync.Mutex
	calls   [][]string
}

func (f *fakeFab) run(_ context.Context, argv ...string) ([]byte, []byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, argv)
	f.mu.Unlock()
	joined := strings.Join(argv, " ")
	if f.failOn != "" && strings.HasPrefix(joined, f.failOn) {
		return nil, []byte(f.failMsg), errors.New("exit 1")
	}
	switch {
	case joined == "config show --origin --json":
		return []byte(f.show), nil, nil
	case joined == "config explain --json":
		return []byte(f.explain), nil, nil
	case strings.HasPrefix(joined, "config show ") && strings.HasSuffix(joined, " --origin --json"):
		if out, ok := f.stacks[argv[2]]; ok {
			return []byte(out), nil, nil
		}
	case strings.HasPrefix(joined, "config set "), strings.HasPrefix(joined, "config unset "):
		return nil, []byte(f.setErr), nil
	}
	f.t.Fatalf("unscripted fab call: %s", joined)
	return nil, nil, nil
}

func (f *fakeFab) callLog() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.calls...)
}

func (f *fakeFab) mutations() []string {
	var out []string
	for _, c := range f.callLog() {
		if len(c) > 1 && (c[1] == "set" || c[1] == "unset") {
			out = append(out, strings.Join(c, " "))
		}
	}
	return out
}

func row(key, valueJSON, origin, detail string) string {
	return `{"key":"` + key + `","value":` + valueJSON + `,"origin":"` + origin + `","origin_detail":"` + detail + `","status":"effective"}`
}

func showJSON(rows ...string) string { return "[" + strings.Join(rows, ",") + "]" }

// baseRows is a machine whose config also carries every agent key gig now
// owns: the reduced client must surface none of them.
func baseRows() []string {
	return []string{
		row("agent.preset", `"codex-review"`, "system", systemPath),
		row("agent.session", `"claude"`, "system", systemPath),
		row("agent.workers", `"claude"`, "system", systemPath),
		row("agent.profiles.review.cli", `"codex"`, "system", systemPath),
		row("agent_presets.mine.description", `"Mine"`, "system", systemPath),
		row("clis.claude.interactive_command", `"claude"`, "default", ""),
		row("dispatch.mode", `"pane"`, "system", systemPath),
		row("dispatch.column_width", `45`, "default", ""),
		row("dispatch.min_cols", `50`, "default", ""),
		row("dispatch.min_rows", `20`, "default", ""),
		row("dispatch.reap_done", `true`, "default", ""),
	}
}

func newFake(t *testing.T, rows ...string) *fakeFab {
	t.Helper()
	if len(rows) == 0 {
		rows = baseRows()
	}
	return &fakeFab{
		t:       t,
		show:    showJSON(rows...),
		explain: `[{"key":"dispatch.mode","description":"How worker stages are launched"}]`,
		stacks:  map[string]string{},
	}
}

func patchOf(t *testing.T, body string) map[string]json.RawMessage {
	t.Helper()
	var p map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatalf("bad patch fixture: %v", err)
	}
	return p
}

func TestRead_notInstalled(t *testing.T) {
	c := New(func(context.Context, ...string) ([]byte, []byte, error) {
		t.Fatal("fab must not be run when it is not installed")
		return nil, nil, nil
	}).WithLookPath(func(string) (string, error) { return "", errors.New("not found") })

	doc, err := c.Read(context.Background())
	if err != nil || doc.Installed {
		t.Fatalf("Read = (%+v, %v), want installed:false and no error", doc, err)
	}
	b, _ := json.Marshal(doc)
	if string(b) != `{"installed":false}` {
		t.Errorf("json = %s, want {\"installed\":false}", b)
	}
}

func TestRead_documentCarriesOnlyDispatchFields(t *testing.T) {
	f := newFake(t)
	doc, err := New(f.run).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !doc.Installed || doc.SystemPath != systemPath {
		t.Errorf("installed/systemPath = %v/%q", doc.Installed, doc.SystemPath)
	}
	var keys []string
	for k := range doc.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"dispatch.column_width", "dispatch.min_cols", "dispatch.min_rows", "dispatch.mode", "dispatch.reap_done"}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("fields = %v, want exactly %v", keys, want)
	}
	if m := doc.Fields["dispatch.mode"]; m.Value != "pane" || m.Origin != "system" || m.OriginDetail != systemPath || m.Description != "How worker stages are launched" {
		t.Errorf("dispatch.mode = %+v", m)
	}
	if cw := doc.Fields["dispatch.column_width"]; cw.Value != float64(45) || cw.Origin != "default" {
		t.Errorf("column_width = %+v", cw)
	}
	if rp := doc.Fields["dispatch.reap_done"]; rp.Value != true {
		t.Errorf("reap_done = %+v", rp)
	}
}

func TestRead_wireDocumentHasNoAgentKeys(t *testing.T) {
	f := newFake(t)
	doc, err := New(f.run).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(doc)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"installed": true, "systemPath": true, "fields": true, "warnings": true}
	for k := range top {
		if !allowed[k] {
			t.Errorf("wire document carries %q; only installed, systemPath, fields and warnings remain", k)
		}
	}
	for _, banned := range []string{"agent.preset", "agent.session", "agent.workers", "agent.profiles", "agent_presets", "clis"} {
		if strings.Contains(string(raw), banned) {
			t.Errorf("wire document mentions %q: %s", banned, raw)
		}
	}
}

func TestRead_runsOnlyConfigShowAndExplain(t *testing.T) {
	f := newFake(t)
	c := New(f.run)
	for i := 0; i < 2; i++ {
		if _, err := c.Read(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	for _, call := range f.callLog() {
		joined := strings.Join(call, " ")
		if joined != "config show --origin --json" && joined != "config explain --json" {
			t.Errorf("unexpected fab call %q: Read runs only config show and explain", joined)
		}
		if call[0] == "agent" {
			t.Errorf("fab agent was run: %v", call)
		}
	}
	shows := 0
	for _, call := range f.callLog() {
		if strings.Join(call, " ") == "config show --origin --json" {
			shows++
		}
	}
	if shows != 2 {
		t.Errorf("show calls = %d, want 2 (no cache)", shows)
	}
}

func TestRead_envShadowCarriesSystemValue(t *testing.T) {
	f := newFake(t, row("dispatch.mode", `"headless"`, "env", "FAB_DISPATCH_MODE"))
	f.stacks["dispatch.mode"] = showJSON(
		row("dispatch.mode", `"headless"`, "env", "FAB_DISPATCH_MODE"),
		row("dispatch.mode", `"pane"`, "system", systemPath),
	)
	doc, err := New(f.run).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := doc.Fields["dispatch.mode"]
	if m.Origin != "env" || m.OriginDetail != "FAB_DISPATCH_MODE" || m.SystemValue != "pane" {
		t.Errorf("dispatch.mode = %+v, want env origin carrying the shadowed system value", m)
	}
}

func TestRead_explainFailureOnlyCostsDescriptions(t *testing.T) {
	f := newFake(t)
	f.failOn, f.failMsg = "config explain", "no explain"
	doc, err := New(f.run).Read(context.Background())
	if err != nil || doc.Fields["dispatch.mode"].Description != "" {
		t.Fatalf("Read = (%+v, %v)", doc, err)
	}
}

func TestRead_showFailureIsCommandError(t *testing.T) {
	f := newFake(t)
	f.failOn, f.failMsg = "config show", "fab: config unreadable"
	_, err := New(f.run).Read(context.Background())
	var ce *CommandError
	if !errors.As(err, &ce) || ce.Stderr != "fab: config unreadable" {
		t.Fatalf("err = %v, want CommandError carrying fab's stderr", err)
	}
}

func TestApply_setAndUnsetArgvInKeyOrder(t *testing.T) {
	f := newFake(t)
	doc, err := New(f.run).Apply(context.Background(),
		patchOf(t, `{"dispatch.reap_done":false,"dispatch.mode":null,"dispatch.column_width":42}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"config set dispatch.column_width 42 --system",
		"config unset dispatch.mode --system",
		"config set dispatch.reap_done false --system",
	}
	if got := f.mutations(); !reflect.DeepEqual(got, want) {
		t.Errorf("mutations = %v, want %v (sorted key order)", got, want)
	}
	if !doc.Installed || len(doc.Fields) != 5 {
		t.Errorf("Apply must return the re-read document, got %+v", doc)
	}
}

func TestApply_acceptsBoundaryValues(t *testing.T) {
	f := newFake(t)
	_, err := New(f.run).Apply(context.Background(), patchOf(t,
		`{"dispatch.column_width":99,"dispatch.mode":"headless","dispatch.min_cols":1,"dispatch.min_rows":1}`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"config set dispatch.column_width 99 --system",
		"config set dispatch.min_cols 1 --system",
		"config set dispatch.min_rows 1 --system",
		"config set dispatch.mode headless --system",
	}
	if got := f.mutations(); !reflect.DeepEqual(got, want) {
		t.Errorf("mutations = %v, want %v", got, want)
	}
}

func TestApply_rejectsEveryNonDispatchKeyBeforeExec(t *testing.T) {
	cases := map[string]string{
		"agent.preset":               `{"agent.preset":"codex-review"}`,
		"agent.preset null":          `{"agent.preset":null}`,
		"agent.session":              `{"agent.session":"claude"}`,
		"agent.workers":              `{"agent.workers":"codex"}`,
		"agent profile cli":          `{"agent.profiles.review.cli":"codex"}`,
		"agent profile tool":         `{"agent.profiles.review.tool":"codex"}`,
		"agent profile model":        `{"agent.profiles.doing.model":"m"}`,
		"preset description":         `{"agent_presets.mine.description":"d"}`,
		"preset whole":               `{"agent_presets.mine":null}`,
		"clis table":                 `{"clis.codex.interactive_command":"codex"}`,
		"providers table":            `{"providers.codex.interactive_command":"codex"}`,
		"unknown key":                `{"dispatch.nope":true}`,
		"valid + agent key mix":      `{"dispatch.mode":"pane","agent.preset":"x"}`,
		"dispatch + preset mix null": `{"dispatch.mode":"pane","agent_presets.x.description":null}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			_, err := New(f.run).Apply(context.Background(), patchOf(t, body))
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("err = %v, want ValidationError (unknown key)", err)
			}
			if got := f.mutations(); len(got) != 0 {
				t.Errorf("mutations = %v, want none", got)
			}
			for _, call := range f.callLog() {
				if call[0] == "agent" {
					t.Errorf("fab agent was run: %v", call)
				}
			}
		})
	}
}

func TestApply_validationRejectsBadDispatchValuesBeforeExec(t *testing.T) {
	cases := map[string]string{
		"bad mode":          `{"dispatch.mode":"weird"}`,
		"mode type":         `{"dispatch.mode":1}`,
		"width zero":        `{"dispatch.column_width":0}`,
		"width 100":         `{"dispatch.column_width":100}`,
		"width fraction":    `{"dispatch.column_width":4.5}`,
		"width string":      `{"dispatch.column_width":"45"}`,
		"min_cols zero":     `{"dispatch.min_cols":0}`,
		"min_rows negative": `{"dispatch.min_rows":-3}`,
		"reap not bool":     `{"dispatch.reap_done":"yes"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			_, err := New(f.run).Apply(context.Background(), patchOf(t, body))
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("err = %v, want ValidationError", err)
			}
			if got := f.mutations(); len(got) != 0 {
				t.Errorf("mutations = %v, want none (reject before exec)", got)
			}
		})
	}
}

func TestApply_stopsAtFirstFailureWithStderr(t *testing.T) {
	f := newFake(t)
	f.failOn, f.failMsg = "config set dispatch.mode", "fab: refusing to set dispatch.mode"
	_, err := New(f.run).Apply(context.Background(), patchOf(t, `{"dispatch.column_width":40,"dispatch.mode":"pane","dispatch.reap_done":true}`))
	var ce *CommandError
	if !errors.As(err, &ce) || ce.Stderr != "fab: refusing to set dispatch.mode" {
		t.Fatalf("err = %v, want CommandError carrying fab stderr", err)
	}
	if got := f.mutations(); len(got) != 2 {
		t.Errorf("mutations = %v, want column_width then the failing mode, nothing after", got)
	}
}

func TestApply_surfacesFabWarnings(t *testing.T) {
	f := newFake(t)
	f.setErr = "warning: dispatch.mode is also set in the project config"
	doc, err := New(f.run).Apply(context.Background(), patchOf(t, `{"dispatch.mode":"pane"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Warnings) == 0 || !strings.Contains(doc.Warnings[0], "also set in the project config") {
		t.Errorf("warnings = %v", doc.Warnings)
	}
}

func TestApply_serializesAcrossClients(t *testing.T) {
	show := showJSON(baseRows()...)
	var mu sync.Mutex
	inFlight, maxInFlight := 0, 0
	run := func(_ context.Context, argv ...string) ([]byte, []byte, error) {
		joined := strings.Join(argv, " ")
		if !strings.HasPrefix(joined, "config set ") && !strings.HasPrefix(joined, "config unset ") {
			if joined == "config show --origin --json" {
				return []byte(show), nil, nil
			}
			return []byte("[]"), nil, nil
		}
		mu.Lock()
		inFlight++
		maxInFlight = max(maxInFlight, inFlight)
		mu.Unlock()
		time.Sleep(2 * time.Millisecond)
		mu.Lock()
		inFlight--
		mu.Unlock()
		return nil, nil, nil
	}
	var wg sync.WaitGroup
	for _, body := range []string{`{"dispatch.mode":"native"}`, `{"dispatch.reap_done":false}`} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := New(run).Apply(context.Background(), patchOf(t, body)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if maxInFlight != 1 {
		t.Errorf("max concurrent set/unset calls = %d, want 1", maxInFlight)
	}
}

func TestApply_notInstalled(t *testing.T) {
	c := New(func(context.Context, ...string) ([]byte, []byte, error) {
		t.Fatal("must not run")
		return nil, nil, nil
	}).WithLookPath(func(string) (string, error) { return "", errors.New("nope") })
	if _, err := c.Apply(context.Background(), patchOf(t, `{"dispatch.mode":"pane"}`)); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("err = %v, want ErrNotInstalled", err)
	}
}
