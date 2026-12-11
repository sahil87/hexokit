package main

import (
	"bytes"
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

// countLegacyRkEntries counts the old hook commands left anywhere in a decoded
// document — the tests' "did removal take every old entry" probe.
func countLegacyRkEntries(v any) int {
	switch x := v.(type) {
	case string:
		if legacyHookCommand(x) {
			return 1
		}
	case map[string]any:
		n := 0
		for _, e := range x {
			n += countLegacyRkEntries(e)
		}
		return n
	case []any:
		n := 0
		for _, e := range x {
			n += countLegacyRkEntries(e)
		}
		return n
	}
	return 0
}

// Old handlers come out of a nested settings document — every generation, in
// mixed groups too — while the person's handlers, groups, keys and empty event
// arrays stay, and gig's entries are never touched.
func TestStripNestedHooks(t *testing.T) {
	gigCmd := "/bin/sh -c '( '\\''/x/xk'\\'' '\\''agent'\\'' '\\''hook'\\'' '\\''--agent'\\'' '\\''claude'\\'' ) >/dev/null 2>&1; exit 0' gig-events:hexokit"
	mixed := map[string]any{"matcher": "Bash", "hooks": []any{
		map[string]any{"type": "command", "command": "/usr/local/bin/guard.sh"},
		asSlice(gen3RkEntry("active")["hooks"])[0],
	}}
	doc := map[string]any{
		"model": "opus",
		"hooks": map[string]any{
			"UserPromptSubmit": []any{legacyRkEntry("active"), gen2RkEntry("active"), gen3RkEntry("active")},
			"PreToolUse":       []any{mixed},
			"Stop":             []any{},
			"SessionStart":     []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": gigCmd}}}},
		},
	}
	if n := stripNestedHooks(doc); n != 4 {
		t.Fatalf("removed %d handlers, want 4", n)
	}
	events := asMap(doc["hooks"])
	if _, ok := events["UserPromptSubmit"]; ok {
		t.Error("an event teardown emptied survived")
	}
	pre := asMap(asSlice(events["PreToolUse"])[0])
	if len(asSlice(pre["hooks"])) != 1 || pre["matcher"] != "Bash" {
		t.Errorf("the mixed group lost the person's handler or matcher: %v", pre)
	}
	if stop, ok := events["Stop"].([]any); !ok || len(stop) != 0 {
		t.Errorf("the person's empty Stop array was not kept: %v", events["Stop"])
	}
	if len(asSlice(events["SessionStart"])) != 1 || doc["model"] != "opus" {
		t.Errorf("gig's entry or the person's keys changed: %v", doc)
	}
	only := map[string]any{"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}}
	if stripNestedHooks(only); only["hooks"] != nil {
		t.Errorf("an emptied hooks object survived: %v", only)
	}
	for _, odd := range []map[string]any{{"hooks": []any{}}, {"hooks": map[string]any{"Stop": map[string]any{}}}} {
		if n := stripNestedHooks(odd); n != 0 {
			t.Errorf("a shape teardown cannot walk lost %d entries: %v", n, odd)
		}
	}
}

// Copilot's run-kit.json: deleted when only old handlers remain, rewritten
// keeping the person's handlers otherwise; an unparseable or duplicate-key
// file is a problem left as it is.
func TestTeardownCopilotFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-kit.json")
	target := legacyTarget{provider: "copilot", kind: legacyHookFile, filePath: path}
	write := func(t *testing.T, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write(t, legacyCopilotFile(testLauncherPath, testStable))
	if changed, err := removeLegacyTarget(target); err != nil || !changed {
		t.Fatalf("old file: remove = %v, %v", changed, err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("a file of old handlers survived")
	}

	write(t, copilotFileWith(t, "/usr/bin/mine"))
	if changed, err := removeLegacyTarget(target); err != nil || !changed {
		t.Fatalf("mixed file: remove = %v, %v", changed, err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "/usr/bin/mine") || strings.Contains(string(got), "agent hook --agent") {
		t.Errorf("mixed file after teardown = %s; want only the person's handler", got)
	}

	for name, content := range map[string]string{
		"whitespace only":   " \n",
		"not JSON":          `{"hooks": {`,
		"a repeated member": `{"version": 1, "note": "a", "note": "b", "hooks": {"agentStop": [{"type": "command", "command": "/x/rk agent hook --agent copilot idle"}, {"type": "command", "command": "/usr/bin/mine"}]}}`,
		"two hooks members": `{"version": 1, "hooks": {"agentStop": [{"type": "command", "command": "/usr/bin/mine"}]}, "hooks": {"agentStop": [{"type": "command", "command": "\"/x/rk\" agent hook --agent copilot idle"}]}}`,
		"invalid UTF-8":     "{\"version\": 1, \"hooks\": {\"agentStop\": [{\"type\": \"command\", \"command\": \"\\\"/x/rk\\\" agent hook --agent copilot idle\", \"note\": \"\xff\"}]}}",
	} {
		write(t, content)
		if _, err := countLegacyEntries(target); !errors.Is(err, errLegacyMalformedJSON) && !errors.Is(err, errLegacyDuplicateKeys) && !errors.Is(err, errLegacyNotUTF8) {
			t.Errorf("%s: err = %v, want a JSON problem", name, err)
		}
		if _, err := removeLegacyTarget(target); err == nil {
			t.Errorf("%s: removal went ahead", name)
		}
		if after, _ := os.ReadFile(path); string(after) != content {
			t.Errorf("%s: the file changed", name)
		}
	}
}

// The OpenCode plugin is deleted when its first line is the old managed-by
// header; a plugin calling the old invocation without it is left for the
// person, and a look-alike owner is not ours.
func TestTeardownOpencodePlugin(t *testing.T) {
	cases := []struct {
		name    string
		content string
		count   int
		err     error
	}{
		{"the two-path plugin", testOpencodePlugin(), 1, nil},
		{"the single-path plugin", legacyOpencodePluginSinglePath(testStable), 1, nil},
		{"an edited old plugin", testOpencodePlugin() + "// my change\n", 1, nil},
		{"another owner sharing the prefix", "// managed-by: rk agent-setup-helper\nexport {};\n", 0, nil},
		{"a copy without the header", "export const x = [\"agent\", \"hook\", \"--agent\", \"opencode\"];\n", 0, errLegacyByHand},
		{"a copy in single quotes", "spawn(RK, ['agent','hook','--agent','opencode', t]);\n", 0, errLegacyByHand},
		{"a copy calling the agent-hook alias", "spawn(RK, [\"agent-hook\", \"--agent\", \"opencode\", t]);\n", 0, errLegacyByHand},
		{"the person's own plugin", "export const x = 1;\n", 0, nil},
	}
	for _, tc := range cases {
		path := filepath.Join(t.TempDir(), "run-kit.js")
		if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}
		n, err := countLegacyEntries(legacyTarget{provider: "opencode", kind: legacyPluginFile, filePath: path})
		if n != tc.count || !errors.Is(err, tc.err) || (tc.err == nil && err != nil) {
			t.Errorf("%s: count = %d, %v; want %d, %v", tc.name, n, err, tc.count, tc.err)
		}
	}
}

// The Kimi block is removed when its markers are plain and unambiguous; a
// file with TOML multiline strings, or an old command outside the block, is
// left for the person.
func TestStripKimiBlock(t *testing.T) {
	block := testKimiBlock()
	stray := "[[hooks]]\nevent = \"Stop\"\ncommand = \"/bin/sh -c '\\\"/x/rk\\\" agent hook --agent kimi idle'\"\n"
	cases := []struct {
		name    string
		content string
		found   bool
		err     error
	}{
		{"no markers", "theme = \"dark\"\n", false, nil},
		{"the old block", "theme = \"dark\"\n" + block, true, nil},
		{"an edited block", strings.Replace(block, "[[hooks]]", "# mine\n[[hooks]]", 1), true, nil},
		{"markers inside a string value", "note = \"\"\"\n" + block + "\"\"\"\n", false, errLegacyByHand},
		{"an old command outside the block", block + stray, false, errLegacyByHand},
		{"an old command and no block", stray, false, errLegacyByHand},
		{"a command line with a \\u escape", block + "[[hooks]]\nevent = \"Stop\"\ncommand = \"sh -c '[ -n \\u0022$TMUX_PANE\\u0022 ] || exit 0; tmux'\"\n", false, errLegacyByHand},
		{"an old inline write outside the block", block + "[[hooks]]\nevent = \"Stop\"\ncommand = " + tomlBasicString(asMap(asSlice(legacyRkEntry("active")["hooks"])[0])["command"].(string)) + "\n", false, errLegacyByHand},
		{"a read-only hook outside the block", "theme = \"dark\"\n" + block + "[[hooks]]\ncommand = \"tmux show-options -pqv @rk_agent_state\"\n", true, nil},
		{"an unterminated block", kimiHooksBlockBegin + "\n", false, errLegacyMarkerBlock},
		{"two blocks", block + block, false, errLegacyMarkerBlock},
		{"end before begin", kimiHooksBlockEnd + "\n" + kimiHooksBlockBegin + "\n", false, errLegacyMarkerBlock},
	}
	for _, tc := range cases {
		next, found, err := stripKimiBlock(tc.content)
		if found != tc.found || !errors.Is(err, tc.err) || (tc.err == nil && err != nil) {
			t.Errorf("%s: found = %v, %v; want %v, %v", tc.name, found, err, tc.found, tc.err)
		}
		if tc.name == "the old block" && next != "theme = \"dark\"\n" {
			t.Errorf("after removal %q, want the person's line only", next)
		}
	}
}

// agy's "run-kit" key is removed through the real reader (numbers decode as
// json.Number); other keys stay.
func TestTeardownAgyKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := writeSettings(path, map[string]any{rkNamedHookKey: legacyAgyEntry(testLauncherPath, testStable), "lint": map[string]any{"Stop": []any{}}}); err != nil {
		t.Fatal(err)
	}
	target := legacyTarget{provider: "agy", kind: legacyNamedJSON, settingsPath: path}
	if changed, err := removeLegacyTarget(target); err != nil || !changed {
		t.Fatalf("remove = %v, %v", changed, err)
	}
	got, _ := readSettings(path)
	if _, ok := got[rkNamedHookKey]; ok || got["lint"] == nil {
		t.Errorf("after teardown %v", got)
	}
}

// A repeated member name anywhere in a document is caught, at any depth.
func TestHasDuplicateKeys(t *testing.T) {
	for doc, want := range map[string]bool{
		`{"a": 1, "b": 2}`:                              false,
		`{"a": 1, "a": 2}`:                              true,
		`{"a": {"x": 1, "x": 2}}`:                       true,
		`{"a": [{"x": 1}, {"x": 2}], "b": []}`:          false,
		`{"a": [{"x": 1, "y": [1, {"x": 2}], "x": 3}]}`: true,
	} {
		if got := hasDuplicateKeys([]byte(doc)); got != want {
			t.Errorf("hasDuplicateKeys(%s) = %v, want %v", doc, got, want)
		}
	}
}

// A JSON rewrite never changes bytes it did not mean to: a file holding
// invalid UTF-8, or one with several hard links, is left for the person.
func TestRewriteRefusesUnsafeFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	doc, _ := marshalSettings(map[string]any{"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}}})
	bad := append([]byte("{\"note\": \"\xff\","), doc[1:]...)
	if err := os.WriteFile(path, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	target := legacyTarget{provider: "claude", kind: legacyJSONHooks, settingsPath: path}
	if changed, err := removeLegacyTarget(target); changed || !errors.Is(err, errLegacyNotUTF8) {
		t.Errorf("invalid UTF-8: remove = %v, %v; want errLegacyNotUTF8", changed, err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, bad) {
		t.Error("the invalid-UTF-8 file changed")
	}

	linked := filepath.Join(dir, "linked.json")
	if err := os.WriteFile(linked, doc, 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.json")
	if err := os.Link(linked, other); err != nil {
		t.Skipf("hard link: %v", err)
	}
	target = legacyTarget{provider: "claude", kind: legacyJSONHooks, settingsPath: linked}
	if changed, err := removeLegacyTarget(target); changed || !errors.Is(err, errLegacyHardLinked) {
		t.Errorf("hard-linked: remove = %v, %v; want errLegacyHardLinked", changed, err)
	}
	if after, _ := os.ReadFile(other); !bytes.Equal(after, doc) {
		t.Error("the other hard link changed")
	}
}
