package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// legacyRkEntry builds a gen-1 entry: the self-contained one-liner that
// inlined the retired @rk_agent_state option.
func legacyRkEntry(state string) map[string]any {
	legacyCmd := `sh -c '[ -n "$TMUX_PANE" ] || exit 0; ` +
		`tmux set-option -pt "$TMUX_PANE" ` + rkHookMarker + ` "` + state + `:$(date +%s)" 2>/dev/null || true'`
	return map[string]any{
		"hooks": []any{map[string]any{"type": "command", "command": legacyCmd}},
	}
}

// gen2RkEntry builds a gen-2 entry: the delegating one-liner through the old
// root form `agent-hook`.
func gen2RkEntry(state string) map[string]any {
	gen2Cmd := `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; ` +
		`"/opt/homebrew/bin/rk" agent-hook --agent claude ` + state + ` 2>/dev/null || true'`
	return map[string]any{
		"hooks": []any{map[string]any{"type": "command", "command": gen2Cmd}},
	}
}

// gen3RkEntry builds a gen-3 entry (the `agent hook` family wrapper the old
// installer wrote).
func gen3RkEntry(state string) map[string]any {
	return map[string]any{
		"hooks": []any{map[string]any{
			"type":    "command",
			"command": legacyAgentStateHookCommand(testLauncherPath, "/opt/homebrew/bin/rk", state, "claude"),
		}},
	}
}

func nonRkGroup(command string) map[string]any {
	return map[string]any{
		"matcher": "Bash",
		"hooks":   []any{map[string]any{"type": "command", "command": command}},
	}
}

// The gen-1 recogniser is bound to the retired unscoped option name.
func TestLegacyRecognizerPinsGen1OptionName(t *testing.T) {
	if rkHookMarker != "@rk"+"_agent_state" {
		t.Fatalf("rkHookMarker = %q, want the retired unscoped option name", rkHookMarker)
	}
}

func TestRemoveLegacyTargetJSONKeepsForeignSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	target := legacyTarget{provider: "claude", kind: legacyJSONHooks, settingsPath: home + "/settings.json"}
	if err := writeSettings(target.settingsPath, map[string]any{
		"model": "opus",
		"hooks": map[string]any{
			"Stop":       []any{gen3RkEntry("idle")},
			"PreToolUse": []any{nonRkGroup("/usr/local/bin/guard.sh")},
		},
	}); err != nil {
		t.Fatal(err)
	}
	changed, err := removeLegacyTarget(target)
	if err != nil || !changed {
		t.Fatalf("removeLegacyTarget = %v, %v", changed, err)
	}
	settings, _ := readSettings(target.settingsPath)
	if settings["model"] != "opus" {
		t.Error("non-hook config lost")
	}
	if countLegacyRkEntries(settings) != 0 {
		t.Error("owned entries survived")
	}
	if len(asSlice(asMap(settings["hooks"])["PreToolUse"])) != 1 {
		t.Error("foreign hook lost")
	}
	if changed, _ := removeLegacyTarget(target); changed {
		t.Error("a second removal reported a change")
	}
}

func TestRemoveLegacyTargetMarkerFileAndBlock(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	file := home + "/hooks/run-kit.json"
	if err := os.MkdirAll(home+"/hooks", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(testOpencodePlugin()), 0o600); err != nil {
		t.Fatal(err)
	}
	fileTarget := legacyTarget{provider: "opencode", kind: legacyPluginFile, filePath: file}
	if count, _ := countLegacyEntries(fileTarget); count != 1 {
		t.Fatalf("marker file count = %d, want 1", count)
	}
	if changed, err := removeLegacyTarget(fileTarget); err != nil || !changed {
		t.Fatalf("remove marker file = %v, %v", changed, err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("owned marker file survived removal")
	}

	block := home + "/config.toml"
	if err := os.WriteFile(block, []byte("theme = \"dark\"\n"+testKimiBlock()), 0o600); err != nil {
		t.Fatal(err)
	}
	blockTarget := legacyTarget{provider: "kimi", kind: legacyMarkerBlock, blockPath: block}
	if changed, err := removeLegacyTarget(blockTarget); err != nil || !changed {
		t.Fatalf("remove marker block = %v, %v", changed, err)
	}
	content, _ := os.ReadFile(block)
	if strings.Contains(string(content), kimiHooksBlockBegin) {
		t.Error("the marker block survived removal")
	}
	if !strings.Contains(string(content), `theme = "dark"`) {
		t.Error("user content around the block was lost")
	}
}

func TestLegacyFindingsNamesEveryFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("KIMI_CODE_HOME", "")
	if err := writeSettings(home+"/.claude/settings.json", map[string]any{"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}}); err != nil {
		t.Fatal(err)
	}
	findings := legacyFindings(home)
	if len(findings) != 1 || findings[0].count != 1 || !strings.HasSuffix(findings[0].path, ".claude/settings.json") {
		t.Errorf("findings = %+v", findings)
	}
}

// --- review 2: bounded non-blocking reads of legacy targets -------------------

// isolatedLegacyHome points HOME and the per-CLI homes at one fresh temp dir.
func isolatedLegacyHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"CODEX_HOME", "COPILOT_HOME", "KIMI_CODE_HOME", "ZDOTDIR"} {
		t.Setenv(v, "")
	}
	return home
}

// A FIFO at a legacy settings path with no writer must be a per-file problem,
// never a hang: the scan reads it non-blocking and refuses the non-regular
// file. (Against the pre-fix blocking read this test times out instead of
// finishing — run it with a short -timeout to see the hang.)
func TestLegacyScanRefusesFIFOSettings(t *testing.T) {
	home := isolatedLegacyHome(t)
	fifo := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(fifo), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	removals, problems := scanLegacy(home)
	if len(removals) != 0 || len(problems) != 1 || problems[0].path != fifo {
		t.Fatalf("scan = %d removals, %+v; want the FIFO as one problem", len(removals), problems)
	}
	if !strings.Contains(problems[0].err.Error(), "not a regular file") {
		t.Errorf("problem = %v, want the non-regular refusal", problems[0].err)
	}
	if advice := legacyProblemAdvice(problems[0]); !strings.Contains(advice, "regular file") {
		t.Errorf("advice = %q, want a regular-file repair", advice)
	}
}

// A directory or an oversized file at a legacy target is likewise a per-file
// problem, not a crash or a silent miss.
func TestLegacyScanRefusesDirectoryAndOversizedTargets(t *testing.T) {
	home := isolatedLegacyHome(t)
	if err := os.MkdirAll(filepath.Join(home, ".codex", "hooks.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	gemini := filepath.Join(home, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(gemini), 0o755); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, legacyReadLimit+1)
	if err := os.WriteFile(gemini, big, 0o600); err != nil {
		t.Fatal(err)
	}
	removals, problems := scanLegacy(home)
	if len(removals) != 0 || len(problems) != 2 {
		t.Fatalf("scan = %d removals, %d problems; want the directory and the oversized file", len(removals), len(problems))
	}
	byPath := map[string]legacyProblem{}
	for _, p := range problems {
		byPath[p.path] = p
	}
	if p := byPath[filepath.Join(home, ".codex", "hooks.json")]; !strings.Contains(p.err.Error(), "not a regular file") {
		t.Errorf("directory target = %v, want the non-regular refusal", p.err)
	}
	if p := byPath[gemini]; !strings.Contains(p.err.Error(), "read limit") {
		t.Errorf("oversized target = %v, want the read-limit refusal", p.err)
	}
}

// A Copilot run-kit.json that does not parse cannot be judged, so it is a
// legacy problem (keeping Copilot out of gig's write), never "no old hooks".
func TestScanLegacyReportsMalformedCopilotHooks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COPILOT_HOME", filepath.Join(home, ".copilot"))
	path := filepath.Join(home, ".copilot", "hooks", "run-kit.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"hooks": {`), 0o600); err != nil {
		t.Fatal(err)
	}
	removals, problems := scanLegacy(home)
	if len(removals) != 0 {
		t.Errorf("removals = %+v, want none", removals)
	}
	if len(problems) != 1 || problems[0].path != path || !errors.Is(problems[0].err, errLegacyMalformedJSON) {
		t.Fatalf("problems = %+v, want the malformed Copilot file", problems)
	}
	if got := legacyProblemAdvice(problems[0]); !strings.Contains(got, "JSON") {
		t.Errorf("advice = %q, want the JSON repair", got)
	}
}

// A failure on one legacy file never leaves later, independent files
// untouched: every removal is attempted and the failures are joined.
func TestRemoveLegacyPlanContinuesPastAFailure(t *testing.T) {
	home := t.TempDir()
	broken := filepath.Join(home, "broken.json")
	if err := os.MkdirAll(broken, 0o755); err != nil { // a directory where a settings file belongs
		t.Fatal(err)
	}
	good := filepath.Join(home, "settings.json")
	wrapper := legacyAgentStateHookCommand(testLauncherPath, "/opt/homebrew/bin/rk", "idle", "claude")
	if err := writeSettings(good, map[string]any{"hooks": map[string]any{
		"Stop": []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": wrapper}}}},
	}}); err != nil {
		t.Fatal(err)
	}
	plan := []legacyRemoval{
		{target: legacyTarget{provider: "gemini", kind: legacyJSONHooks, settingsPath: broken}, count: 1},
		{target: legacyTarget{provider: "claude", kind: legacyJSONHooks, settingsPath: good}, count: 1},
	}
	var out bytes.Buffer
	err := removeLegacyPlan(newSinkWriters(&out, &out), plan)
	if err == nil || !strings.Contains(err.Error(), broken) {
		t.Fatalf("error = %v, want the broken file named", err)
	}
	if n, err := countLegacyEntries(plan[1].target); err != nil || n != 0 {
		t.Errorf("the later file still holds %d entries (%v); its removal must run", n, err)
	}
}

// The legacy read cap is for legacy agent configs only: a shell startup file
// beyond it still reads in full, so the tmux guard and gui blocks are kept.
func TestReadSkillHasNoLegacyCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".bashrc")
	big := strings.Repeat("# filler\n", legacyReadLimit/9+1000)
	if err := os.WriteFile(path, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readSkill(path)
	if err != nil || len(got) != len(big) {
		t.Fatalf("readSkill = %d bytes, %v; want all %d bytes", len(got), err, len(big))
	}
	if _, _, err := readLegacyFile(path); !errors.Is(err, errFileTooLarge) {
		t.Errorf("readLegacyFile = %v, want errFileTooLarge for a legacy config this size", err)
	}
}

// writeSettings writes a settings fixture as indented JSON, creating the
// parent directory — the shape the old installers produced.
func writeSettings(path string, m map[string]any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := marshalSettings(m)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// legacyWrapperSettings is a settings document holding one historical claude
// wrapper beside the person's own keys.
func legacyWrapperSettings(extra map[string]any) map[string]any {
	wrapper := legacyAgentStateHookCommand(testLauncherPath, "/opt/homebrew/bin/rk", "idle", "claude")
	doc := map[string]any{"hooks": map[string]any{
		"Stop": []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": wrapper}}}},
	}}
	for k, v := range extra {
		doc[k] = v
	}
	return doc
}

// Deleting the old plugin never prunes its parent: a plugins directory that is
// a symlink into a dotfiles tree stays, with the person's other plugins.
func TestDeleteLegacyPluginKeepsASymlinkedParent(t *testing.T) {
	root := t.TempDir()
	dotfiles := filepath.Join(root, "dotfiles", "plugins")
	if err := os.MkdirAll(dotfiles, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dotfiles, "mine.js"), []byte("export {};\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dotfiles, "run-kit.js"), []byte(testOpencodePlugin()), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "opencode", "plugins")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfiles, link); err != nil {
		t.Fatal(err)
	}
	target := legacyTarget{provider: "opencode", kind: legacyPluginFile, filePath: filepath.Join(link, "run-kit.js")}
	if changed, err := removeLegacyTarget(target); err != nil || !changed {
		t.Fatalf("remove = %v, %v; want the plugin removed", changed, err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the plugins symlink did not survive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(link, "mine.js")); err != nil {
		t.Errorf("the person's plugin is unreachable: %v", err)
	}
}

// A whole legacy file that is itself a symlink is the person's to remove: a
// problem, never a deletion.
func TestWholeLegacyFileSymlinkIsAProblem(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real.js")
	if err := os.WriteFile(real, []byte(testOpencodePlugin()), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "run-kit.js")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	target := legacyTarget{provider: "opencode", kind: legacyPluginFile, filePath: link}
	if _, err := countLegacyEntries(target); !errors.Is(err, errLegacySymlinkedFile) {
		t.Fatalf("count err = %v, want errLegacySymlinkedFile", err)
	}
	if changed, err := removeLegacyTarget(target); changed || !errors.Is(err, errLegacySymlinkedFile) {
		t.Fatalf("remove = %v, %v; want refused", changed, err)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the symlink was removed: %v", err)
	}
	if got, _ := os.ReadFile(real); string(got) != testOpencodePlugin() {
		t.Errorf("the link's target changed: %q", got)
	}
}

// A settings file reached through a dotfiles symlink is rewritten behind the
// link: the link stays a link, the real file keeps its mode, and the person's
// keys survive.
func TestWriteLegacyFileFollowsSymlinksAndKeepsMode(t *testing.T) {
	// A restrictive umask must not narrow the kept mode.
	old := syscall.Umask(0o077)
	t.Cleanup(func() { syscall.Umask(old) })
	root := t.TempDir()
	real := filepath.Join(root, "dotfiles", "settings.json")
	if err := writeSettings(real, legacyWrapperSettings(map[string]any{"theme": "dark"})); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(real, 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	target := legacyTarget{provider: "claude", kind: legacyJSONHooks, settingsPath: link}
	if changed, err := removeLegacyTarget(target); err != nil || !changed {
		t.Fatalf("remove = %v, %v", changed, err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the settings symlink was replaced: %v", err)
	}
	info, err := os.Stat(real)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("real file mode = %v, %v; want 0640", info.Mode().Perm(), err)
	}
	got, err := readSettings(real)
	if err != nil || got["theme"] != "dark" || got["hooks"] != nil {
		t.Errorf("settings after removal = %v, %v; want theme kept and hooks gone", got, err)
	}
}

// A write that fails part-way (here a file-size limit, run in a child process)
// leaves the original settings byte-identical, never a truncated document.
func TestWriteLegacyFileFailureLeavesTheOriginal(t *testing.T) {
	if path := os.Getenv("RK_LEGACY_FSIZE_CHILD"); path != "" {
		signal.Ignore(syscall.SIGXFSZ)
		limit := syscall.Rlimit{Cur: 64 << 10, Max: 64 << 10}
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			os.Exit(3)
		}
		target := legacyTarget{provider: "claude", kind: legacyJSONHooks, settingsPath: path}
		if _, err := removeLegacyTarget(target); err == nil {
			os.Exit(4)
		}
		os.Exit(0)
	}
	if runtime.GOOS != "linux" {
		t.Skip("RLIMIT_FSIZE behaviour is checked on linux")
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := writeSettings(path, legacyWrapperSettings(map[string]any{"notes": strings.Repeat("x", 100<<10)})); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestWriteLegacyFileFailureLeavesTheOriginal$")
	cmd.Env = append(os.Environ(), "RK_LEGACY_FSIZE_CHILD="+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("settings changed after a failed write (%d → %d bytes, %v)", len(before), len(after), err)
	}
}

// An unreadable file gets access advice, never advice to edit content nobody
// could read.
func TestLegacyAdviceForAccessErrors(t *testing.T) {
	p := legacyProblem{path: "/x/config.toml", err: fmt.Errorf("open /x/config.toml: %w", fs.ErrPermission), kind: legacyMarkerBlock}
	got := legacyProblemAdvice(p)
	if !strings.Contains(got, "readable") || strings.Contains(got, "marker block") {
		t.Errorf("advice = %q, want access advice", got)
	}
}

// testStable is the brew-prefix path the fixtures' old installs embedded.
const testStable = "/opt/homebrew/bin/rk"

// testOpencodePlugin is a plugin exactly as the old installer wrote it.
func testOpencodePlugin() string { return legacyOpencodePlugin(testLauncherPath, testStable) }

// testKimiBlock is a Kimi block exactly as the old installer wrote it.
func testKimiBlock() string { return legacyKimiBlock(testLauncherPath, testStable) }

// countLegacyRkEntries counts the old wrappers left anywhere in a settings
// document — the tests' "did removal take every old entry" probe.
func countLegacyRkEntries(settings map[string]any) int { return countWrappers(settings) }

// Exact old groups come out of a nested settings document, every generation
// included; the person's groups, keys and already-empty event arrays stay.
func TestRemoveExactNestedGroups(t *testing.T) {
	settings := map[string]any{
		"model": "opus",
		"hooks": map[string]any{
			"UserPromptSubmit": []any{legacyRkEntry("active"), gen2RkEntry("active"), gen3RkEntry("active")},
			"Notification": []any{
				legacyNestedGroup(historicalRow{"Notification", "idle_prompt", agentStateIdle}, legacyAgentStateHookCommand(testLauncherPath, testStable, agentStateIdle, "claude")),
			},
			"PreToolUse": []any{nonRkGroup("/usr/local/bin/guard.sh")},
			"Stop":       []any{},
		},
	}
	next, n, err := removeExactNestedGroups(settings)
	if err != nil || n != 4 {
		t.Fatalf("removed %d, %v; want 4 groups", n, err)
	}
	events := asMap(next["hooks"])
	if _, ok := events["UserPromptSubmit"]; ok {
		t.Error("an event we emptied survived")
	}
	if len(asSlice(events["PreToolUse"])) != 1 || next["model"] != "opus" {
		t.Errorf("the person's content changed: %v", next)
	}
	if stop, ok := events["Stop"].([]any); !ok || len(stop) != 0 {
		t.Errorf("the person's empty Stop array was not kept: %v", events["Stop"])
	}
	if countWrappers(next) != 0 {
		t.Error("an old wrapper survived")
	}
	onlyOurs := map[string]any{"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}}
	if next, _, _ := removeExactNestedGroups(onlyOurs); next["hooks"] != nil {
		t.Errorf("an emptied hooks object survived: %v", next)
	}
}

// Any old wrapper outside an exactly regenerated group leaves the whole
// document untouched and named: an edited handler, a mixed group, a moved or
// copied entry, another provider's wrapper, a wrong matcher.
func TestRemoveExactNestedGroupsRefusesChangedEntries(t *testing.T) {
	cmd := legacyAgentStateHookCommand(testLauncherPath, testStable, agentStateIdle, "claude")
	handler := func(extra map[string]any) map[string]any {
		h := map[string]any{"type": "command", "command": cmd}
		for k, v := range extra {
			h[k] = v
		}
		return h
	}
	cases := map[string]map[string]any{
		"a handler with added keys":                  {"Stop": []any{map[string]any{"hooks": []any{handler(map[string]any{"timeout": 5, "statusMessage": "x"})}}}},
		"a group with added keys":                    {"Stop": []any{map[string]any{"hooks": []any{handler(nil)}, "note": "mine"}}},
		"a mixed group":                              {"Stop": []any{map[string]any{"hooks": []any{handler(nil), map[string]any{"type": "command", "command": "/usr/bin/mine"}}}}},
		"an event never hooked":                      {"PostToolUse": []any{map[string]any{"hooks": []any{handler(nil)}}}},
		"a state on the wrong event":                 {"UserPromptSubmit": []any{map[string]any{"hooks": []any{handler(nil)}}}},
		"a wrong matcher":                            {"Stop": []any{map[string]any{"matcher": "Bash", "hooks": []any{handler(nil)}}}},
		"a wrapper whose CLI never hooked the event": {"Stop": []any{gen3RkEntryFor("gemini", agentStateIdle)}},
		"a whole-file CLI's wrapper":                 {"Stop": []any{gen3RkEntryFor("copilot", agentStateIdle)}},
		"a wrapper in an odd shape":                  {"Stop": map[string]any{"hooks": []any{handler(nil)}}},
	}
	for name, hooks := range cases {
		if _, _, err := removeExactNestedGroups(map[string]any{"hooks": hooks}); !errors.Is(err, errLegacyChanged) {
			t.Errorf("%s: err = %v, want errLegacyChanged", name, err)
		}
	}
	for name, doc := range map[string]map[string]any{
		"no hooks":         {"model": "opus"},
		"hooks as a list":  {"hooks": []any{}},
		"the person's own": {"hooks": map[string]any{"Stop": []any{nonRkGroup("/usr/bin/mine")}}},
	} {
		if _, n, err := removeExactNestedGroups(doc); n != 0 || err != nil {
			t.Errorf("%s: removed %d, %v; want nothing, no problem", name, n, err)
		}
	}
}

// gen3RkEntryFor builds a gen-3 group for another provider.
func gen3RkEntryFor(provider, state string) map[string]any {
	return map[string]any{"hooks": []any{map[string]any{
		"type": "command", "command": legacyAgentStateHookCommand(testLauncherPath, testStable, state, provider),
	}}}
}

// agy's key is judged through the real file reader, whose numbers decode as
// json.Number: the exact old value is removed, anything else is named.
func TestRemoveExactAgyKeyThroughTheReader(t *testing.T) {
	write := func(t *testing.T, doc map[string]any) legacyTarget {
		t.Helper()
		path := filepath.Join(t.TempDir(), "hooks.json")
		if err := writeSettings(path, doc); err != nil {
			t.Fatal(err)
		}
		return legacyTarget{provider: "agy", kind: legacyNamedJSON, settingsPath: path}
	}
	for _, paths := range [][2]string{{testLauncherPath, testStable}, {"", testStable}} {
		target := write(t, map[string]any{rkNamedHookKey: legacyAgyEntry(paths[0], paths[1]), "lint": map[string]any{}})
		if changed, err := removeLegacyTarget(target); err != nil || !changed {
			t.Fatalf("launcher %q: remove = %v, %v; want the old key removed", paths[0], changed, err)
		}
		got, _ := readSettings(target.settingsPath)
		if _, ok := got[rkNamedHookKey]; ok || got["lint"] == nil {
			t.Errorf("launcher %q: after removal %v", paths[0], got)
		}
	}
	edited := legacyAgyEntry(testLauncherPath, testStable)
	asMap(asSlice(edited["Stop"])[0])["timeout"] = map[string]any{"mine": true}
	for name, doc := range map[string]map[string]any{
		"an edited value":     {rkNamedHookKey: edited},
		"a string value":      {rkNamedHookKey: "mine"},
		"a wrapper elsewhere": {"mine": legacyAgyEntry(testLauncherPath, testStable)},
	} {
		target := write(t, doc)
		before, _ := os.ReadFile(target.settingsPath)
		if changed, err := removeLegacyTarget(target); changed || !errors.Is(err, errLegacyChanged) {
			t.Errorf("%s: remove = %v, %v; want errLegacyChanged", name, changed, err)
		}
		if after, _ := os.ReadFile(target.settingsPath); !bytes.Equal(before, after) {
			t.Errorf("%s: the file changed", name)
		}
	}
}

// Copilot's file is the old xk's only byte-for-byte; any other file holding an
// old wrapper is named, and a file without one is not ours.
func TestCopilotFileOwnershipIsExact(t *testing.T) {
	exact := legacyCopilotFile(testLauncherPath, testStable)
	var doc map[string]any
	if err := json.Unmarshal([]byte(exact), &doc); err != nil {
		t.Fatal(err)
	}
	copied := cloneJSONMap(doc)
	hooks := asMap(copied["hooks"])
	hooks["postToolUse"] = hooks["preToolUse"]
	withCopy, _ := json.MarshalIndent(copied, "", "  ")
	cases := []struct {
		name    string
		content string
		owned   bool
		err     error
	}{
		{"the old file", exact, true, nil},
		{"the old single-path file", legacyCopilotFile("", testStable), true, nil},
		{"an entry copied to another event", string(withCopy) + "\n", false, errLegacyChanged},
		{"reformatted", strings.ReplaceAll(exact, "  ", "    "), false, errLegacyChanged},
		{"the person's own", `{"version": 1, "hooks": {"agentStop": [{"type": "command", "command": "/usr/bin/mine"}]}}`, false, nil},
		{"not JSON", `{"hooks": {`, false, errLegacyMalformedJSON},
		{"empty", "  \n", false, nil},
	}
	for _, tc := range cases {
		owned, err := markerFileOwnership(legacyHookFile, tc.content)
		if owned != tc.owned || !errors.Is(err, tc.err) || (tc.err == nil && err != nil) {
			t.Errorf("%s: owned = %v, %v; want %v, %v", tc.name, owned, err, tc.owned, tc.err)
		}
	}
}

// The OpenCode plugin is the old xk's only when it equals one of the two
// plugin versions the old installer generated.
func TestOpencodePluginOwnershipIsExact(t *testing.T) {
	cases := []struct {
		name    string
		content string
		owned   bool
		err     error
	}{
		{"the two-path plugin", testOpencodePlugin(), true, nil},
		{"the two-path plugin without a launcher", legacyOpencodePlugin("", testStable), true, nil},
		{"the single-path plugin", legacyOpencodePluginSinglePath(testStable), true, nil},
		{"an edited plugin", testOpencodePlugin() + "// my change\n", false, errLegacyChanged},
		{"another owner sharing the prefix", "// managed-by: rk agent-setup-helper\nexport {};\n", false, errLegacyChanged},
		{"the person's own plugin", "export const x = 1;\n", false, nil},
	}
	for _, tc := range cases {
		owned, err := markerFileOwnership(legacyPluginFile, tc.content)
		if owned != tc.owned || !errors.Is(err, tc.err) || (tc.err == nil && err != nil) {
			t.Errorf("%s: owned = %v, %v; want %v, %v", tc.name, owned, err, tc.owned, tc.err)
		}
	}
}

// The Kimi block is removed only when it equals the block the old installer
// generated; any other marker arrangement or block content leaves the file.
func TestRemoveExactKimiBlock(t *testing.T) {
	block := testKimiBlock()
	edited := strings.Replace(block, "event = \"Stop\"", "event = \"Stop\"\nmatcher = \"mine\"", 1)
	cases := []struct {
		name    string
		content string
		found   bool
		err     error
	}{
		{"no markers", "theme = \"dark\"\n", false, nil},
		{"the old block", "theme = \"dark\"\n" + block, true, nil},
		{"the old single-path block", legacyKimiBlock("", testStable), true, nil},
		{"an edited block", edited, false, errLegacyChanged},
		{"markers inside a string value", "note = \"\"\"\n" + kimiHooksBlockBegin + "\nmine\n" + kimiHooksBlockEnd + "\n\"\"\"\n", false, errLegacyChanged},
		{"an unterminated block", kimiHooksBlockBegin + "\n", false, errLegacyMarkerBlock},
		{"two blocks", block + block, false, errLegacyMarkerBlock},
		{"end before begin", kimiHooksBlockEnd + "\n" + kimiHooksBlockBegin + "\n", false, errLegacyMarkerBlock},
	}
	for _, tc := range cases {
		next, found, err := removeExactKimiBlock(tc.content)
		if found != tc.found || !errors.Is(err, tc.err) || (tc.err == nil && err != nil) {
			t.Errorf("%s: found = %v, %v; want %v, %v", tc.name, found, err, tc.found, tc.err)
		}
		if tc.name == "the old block" && next != "theme = \"dark\"\n" {
			t.Errorf("after removal %q, want the person's line only", next)
		}
	}
}
