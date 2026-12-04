package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rk/internal/testutil"

	"gopkg.in/yaml.v3"
)

func TestCoordinatorRolloutStarters(t *testing.T) {
	schema, err := coordinatorSchema()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"single", "paired"} {
		b, err := os.ReadFile("starters/" + name + "/coordinator.yaml")
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := yaml.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		if err := schema.Validate(fields); err != nil {
			t.Fatal(err)
		}
		if fields["autonomy"].(map[string]any)["default"] != "ask" {
			t.Fatal("unsafe default")
		}
		for _, v := range fields["features"].(map[string]any) {
			if v != false {
				t.Fatal("enabled starter feature")
			}
		}
	}
}

func rolloutSandbox(t *testing.T) (home, project string) {
	t.Helper()
	temp, _ := setupSandbox(t, nil)
	home, err := filepath.EvalSymlinks(temp)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	project = filepath.Join(home, "project")
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	stubClaudeOnPath(t, true)
	return home, project
}

func rolloutCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newAgentSetupCmd("setup", false)
	buf := new(bytes.Buffer)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return buf.String(), err
}

func TestCoordinatorRolloutLifecycle(t *testing.T) {
	home, project := rolloutSandbox(t)
	store := filepath.Join(home, "state", "hexokit", "coordinator")
	cfg := filepath.Join(project, "coordinator.yaml")
	settings := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	managed := rkHookEntry(claudeHooks()[0], testLauncherPath, "/usr/bin/rk", "claude")
	foreign := []any{
		map[string]any{"type": "command", "command": "local-first agent hook context --agent claude"},
		map[string]any{"type": "command", "command": `tmux set-option -pt "$TMUX_PANE" @local_badge "#{@rk_agent_state}"`},
		map[string]any{"type": "prompt", "prompt": "local-second"},
	}
	mixed := map[string]any{"matcher": "custom", "extra": true, "hooks": []any{
		foreign[0], asSlice(legacyRkEntry("idle")["hooks"])[0], foreign[1],
		asSlice(gen2RkEntry("active")["hooks"])[0], asSlice(managed["hooks"])[0], foreign[2],
	}}
	const envValue = "fixture-env-value"
	const startupLine = "# fixture-startup-line"
	startup := filepath.Join(home, ".zshenv")
	if err := os.WriteFile(startup, []byte(startupLine+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeSettings(settings, map[string]any{"env": map[string]any{"SAMPLE": envValue}, "theme": "local", "hooks": map[string]any{"PreToolUse": []any{mixed}}}); err != nil {
		t.Fatal(err)
	}
	before := readFileOrEmpty(t, settings)
	run := func(args ...string) string {
		t.Helper()
		out, err := rolloutCommand(t, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	preview := run("--coordinator", "single", "--dry-run", "--yes")
	if readFileOrEmpty(t, settings) != before || readFileOrEmpty(t, startup) != startupLine+"\n" {
		t.Fatal("preview changed a user file")
	}
	for _, private := range []string{envValue, startupLine, "local-first", "@local_badge", "local-second"} {
		if strings.Contains(preview, private) {
			t.Fatal("coordinator preview included private file content")
		}
	}
	for _, summary := range []string{"seat cards", "PreToolUse", "rk-owned", "pending artifact updates"} {
		if !strings.Contains(preview, summary) {
			t.Errorf("missing coordinator preview summary %q", summary)
		}
	}
	ordinary := run("--dry-run")
	for _, private := range []string{envValue, startupLine, "local-first"} {
		if !strings.Contains(ordinary, private) {
			t.Fatal("ordinary setup dry run lost the requested file diff")
		}
	}
	for _, path := range []string{cfg, store, filepath.Join(home, ".agents", "skills", "coordinator", "SKILL.md")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("preview wrote %s: %v", path, err)
		}
	}
	checkGroup := func() {
		t.Helper()
		st, err := readSettings(settings)
		if err != nil {
			t.Fatal(err)
		}
		event := asSlice(asMap(st["hooks"])["PreToolUse"])
		group := asMap(event[0])
		if group["matcher"] != "custom" || group["extra"] != true || !reflect.DeepEqual(group["hooks"], foreign) || st["theme"] != "local" {
			t.Fatal("foreign handlers, order or group metadata changed")
		}
	}
	run("--coordinator", "single", "--yes")
	checkGroup()
	if s := readFileOrEmpty(t, filepath.Join(home, ".agents", "skills", "coordinator", "SKILL.md")); !strings.Contains(s, "rk skill coordinator") {
		t.Fatal("missing coordinator skill")
	}
	original := readFileOrEmpty(t, cfg)
	if !strings.Contains(original, "records_dir:") {
		t.Fatal("missing records_dir")
	}
	plan, err := prepareRollout(singleStarter, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(store, "grants.jsonl"), filepath.Join(store, "assignments.jsonl"), filepath.Join(plan.records, "LEDGER.md")} {
		st, err := os.Lstat(path)
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("bad private file %s: %v", path, err)
		}
	}
	cards, err := filepath.Glob(filepath.Join(plan.records, "seats", "*.md"))
	if err != nil || len(cards) != 2 {
		t.Fatal("missing seat cards")
	}
	if err := os.WriteFile(cards[0], []byte("prior history"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store, "grants.jsonl"), []byte("prior stream\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("--coordinator", "paired", "--yes")
	checkGroup()
	if readFileOrEmpty(t, cfg) != original || readFileOrEmpty(t, cards[0]) != "prior history" || readFileOrEmpty(t, filepath.Join(store, "grants.jsonl")) != "prior stream\n" {
		t.Fatal("rerun replaced existing data")
	}
	run("--uninstall", "--yes")
	checkGroup()
	if readFileOrEmpty(t, cards[0]) != "prior history" {
		t.Fatal("hook uninstall changed private records")
	}
}

func TestCoordinatorRolloutExistingConfig(t *testing.T) {
	home, project := rolloutSandbox(t)
	conf := filepath.Join(project, "coordinator.yaml")
	records := filepath.Join(home, "private", "named")
	data := []byte("records_dir: " + records + "\nmachines: {desk: {reach: local}}\nworkers: [{name: 'bench / α', role: measurer, machine: desk, target: '=work:bench', agent: codex, areas: [checks]}]\n")
	if err := os.WriteFile(conf, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rolloutCommand(t, "--coordinator", "paired", "--yes"); err == nil {
		t.Fatal("YAML redirected bootstrap without owner confirmation")
	}
	if _, err := rolloutCommand(t, "--coordinator", "paired", "--coordinator-records", records, "--yes"); err != nil {
		t.Fatal(err)
	}
	cards, err := filepath.Glob(filepath.Join(records, "seats", "*.md"))
	if err != nil || len(cards) != 1 {
		t.Fatal("missing opaque seat card")
	}
	for _, want := range []string{"bench / α", "measurer", "checks", "Standing rules", "Lessons learned", "Known pitfalls", "Session history", "| Session | Handover ID | Handover path | Archived transcript path |"} {
		if !strings.Contains(readFileOrEmpty(t, cards[0]), want) {
			t.Errorf("missing %s", want)
		}
	}
	if readFileOrEmpty(t, conf) != string(data) {
		t.Fatal("existing configuration overwritten")
	}
}

func TestCoordinatorRolloutUnsafeInputs(t *testing.T) {
	home, project := rolloutSandbox(t)
	config := filepath.Join(project, "coordinator.yaml")
	if err := os.Symlink(filepath.Join(home, "absent"), config); err != nil {
		t.Fatal(err)
	}
	if _, err := rolloutCommand(t, "--coordinator", "single", "--yes"); err == nil {
		t.Fatal("accepted linked starter")
	}
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("{}\n---\n{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := rolloutCommand(t, "--coordinator", "single", "--yes"); err == nil {
		t.Fatal("accepted multiple config documents")
	}
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(project, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(project, "state"))
	if _, err := rolloutCommand(t, "--coordinator", "single", "--yes"); err == nil {
		t.Fatal("created store in worktree")
	}
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Fatal("invalid setup left config")
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	store := filepath.Join(home, "state", "hexokit", "coordinator")
	if err := os.MkdirAll(store, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "untouched"), filepath.Join(store, "grants.jsonl")); err != nil {
		t.Fatal(err)
	}
	if _, err := rolloutCommand(t, "--coordinator", "single", "--yes"); err == nil {
		t.Fatal("accepted linked grant store")
	}
	if _, err := os.Stat(filepath.Join(home, "untouched")); !os.IsNotExist(err) {
		t.Fatal("followed store link")
	}
}

func TestCoordinatorRolloutDeclined(t *testing.T) {
	home, project := rolloutSandbox(t)
	var out bytes.Buffer
	err := runCoordinatorRollout(newSinkWriters(&out, &out), strings.NewReader("no\n"), "single", "", consent{stdinIsTTY: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(project, "coordinator.yaml"), filepath.Join(home, "state"), filepath.Join(home, ".agents")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("declined setup changed %s: %v", path, err)
		}
	}
}

func TestCoordinatorPreviewValidationKeepsInputsPrivate(t *testing.T) {
	home, project := rolloutSandbox(t)
	const marker = "fixture-private-input"
	config := filepath.Join(project, "coordinator.yaml")
	for _, body := range []string{
		"workers: " + marker,
		marker + ": 1\n" + marker + ": 2\n",
	} {
		if err := os.WriteFile(config, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		output, err := rolloutCommand(t, "--coordinator", "single", "--dry-run")
		if err == nil || strings.Contains(err.Error()+output, marker) {
			t.Fatal("invalid project config must fail without revealing its contents")
		}
	}
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte("{"+marker), 0o600); err != nil {
		t.Fatal(err)
	}
	output, err := rolloutCommand(t, "--coordinator", "single", "--dry-run", "--yes")
	if err == nil || strings.Contains(err.Error()+output, marker) {
		t.Fatal("invalid harness settings must fail without revealing their contents")
	}
	if _, err := os.Lstat(config); !os.IsNotExist(err) {
		t.Fatal("validation failure wrote the starter")
	}
}

func TestCoordinatorPreviewLeavesOwnedSkillAndGigUntouched(t *testing.T) {
	home, _ := rolloutSandbox(t)
	_, calls := testutil.GigOnPath(t, testutil.GigStub{})
	path := coordinatorPointer.path(home, false)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const marker = "fixture-private-skill"
	current := operatorSkillMarker + "\n" + marker + "\n"
	if err := os.WriteFile(path, []byte(current), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := rolloutCommand(t, "--coordinator", "paired", "--yes", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, marker) || readFileOrEmpty(t, path) != current {
		t.Fatal("coordinator preview disclosed or modified a skill file")
	}
	if len(testutil.ReadGigCalls(t, calls)) != 0 {
		t.Fatal("coordinator preview invoked gig")
	}
}
