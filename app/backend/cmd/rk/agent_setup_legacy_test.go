package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

func TestUnmergeHooksRemovesOnlyOwnedEntries(t *testing.T) {
	settings := map[string]any{
		"hooks": map[string]any{
			"UserPromptSubmit": []any{legacyRkEntry("active"), gen2RkEntry("active"), gen3RkEntry("active")},
			"PreToolUse":       []any{nonRkGroup("/usr/local/bin/guard.sh")},
		},
	}
	unmergeHooks(settings)

	if got := countLegacyRkEntries(settings); got != 0 {
		t.Errorf("rk entries after removal = %d, want 0", got)
	}
	preTool := asSlice(asMap(settings["hooks"])["PreToolUse"])
	if len(preTool) != 1 {
		t.Fatalf("PreToolUse entries after removal = %d, want 1 (the guard)", len(preTool))
	}
	if cmd, _ := asMap(asSlice(asMap(preTool[0])["hooks"])[0])["command"].(string); !strings.Contains(cmd, "guard.sh") {
		t.Errorf("surviving PreToolUse entry is not the guard: %q", cmd)
	}
}

func TestUnmergeHooksDropsEmptyEventAndRoot(t *testing.T) {
	settings := map[string]any{
		"hooks": map[string]any{"Stop": []any{gen3RkEntry("idle")}},
	}
	unmergeHooks(settings)
	if _, ok := settings["hooks"]; ok {
		t.Errorf("empty hooks object should be removed, got %v", settings["hooks"])
	}
}

// A matcher group holding both an owned handler and a foreign one keeps the
// foreign handler, its matcher and the group.
func TestUnmergeHooksKeepsForeignHandlersInMixedGroups(t *testing.T) {
	owned := asSlice(gen3RkEntry("active")["hooks"])[0]
	foreign := map[string]any{"type": "command", "command": "/usr/local/bin/guard.sh"}
	settings := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{"matcher": "Bash", "hooks": []any{foreign, owned}}},
		},
	}
	unmergeHooks(settings)
	group := asMap(asSlice(asMap(settings["hooks"])["PreToolUse"])[0])
	if len(asSlice(group["hooks"])) != 1 {
		t.Fatalf("mixed group handlers = %v, want only the foreign one", group["hooks"])
	}
	if group["matcher"] != "Bash" {
		t.Errorf("foreign group's matcher lost: %v", group)
	}
}

func TestUnmergeHooksLeavesEmptyEventArrays(t *testing.T) {
	settings := map[string]any{"hooks": map[string]any{"Stop": []any{}}}
	unmergeHooks(settings)
	if stop, ok := asMap(settings["hooks"])["Stop"].([]any); !ok || len(stop) != 0 {
		t.Fatalf("hooks = %v, want the empty Stop array kept", settings["hooks"])
	}

	settings = map[string]any{
		"hooks": map[string]any{
			"Stop":             []any{},
			"UserPromptSubmit": []any{gen2RkEntry("active")},
		},
	}
	unmergeHooks(settings)
	events := asMap(settings["hooks"])
	if _, kept := events["Stop"]; !kept {
		t.Errorf("hooks = %v, want the empty Stop array kept", events)
	}
	if _, kept := events["UserPromptSubmit"]; kept {
		t.Errorf("hooks = %v, want the event rk emptied removed", events)
	}
}

func TestUnmergeNamedHookRemovesOnlyTheOwnedKey(t *testing.T) {
	settings := map[string]any{
		rkNamedHookKey: map[string]any{"Stop": []any{}},
		"lint-checker": map[string]any{"PostToolUse": []any{}},
	}
	unmergeNamedHook(settings)
	if _, ok := settings[rkNamedHookKey]; ok {
		t.Error("the owned named key survived")
	}
	if _, ok := settings["lint-checker"]; !ok {
		t.Error("a foreign named hook was removed")
	}
}

// The gen-1 recogniser is bound to the retired unscoped option name.
func TestLegacyRecognizerPinsGen1OptionName(t *testing.T) {
	if rkHookMarker != "@rk"+"_agent_state" {
		t.Fatalf("rkHookMarker = %q, want the retired unscoped option name", rkHookMarker)
	}
}

// A marker file is wholly the older xk's only when it parses and every
// handler's command is a COMPLETE historical wrapper: a user command whose
// text merely contains the invocation words is not ours, and a file mixing
// the two is an error (the whole-file removal must not run).
func TestMarkerFileOwnershipRequiresCompleteWrappers(t *testing.T) {
	wrapper := legacyAgentStateHookCommand(testLauncherPath, "/opt/homebrew/bin/rk", "idle", "copilot")
	lookAlike := `/bin/sh -c '... agent hook ...'`
	hooks := func(commands ...string) string {
		entries := make([]any, 0, len(commands))
		for _, c := range commands {
			entries = append(entries, map[string]any{"type": "command", "command": c})
		}
		data, _ := json.MarshalIndent(map[string]any{"hooks": map[string]any{"agentStop": entries}}, "", "  ")
		return string(data)
	}

	if owned, err := markerFileOwnership(legacyHookFile, hooks(wrapper)); err != nil || !owned {
		t.Errorf("a wholly-wrapped file = %v, %v; want owned", owned, err)
	}
	if owned, err := markerFileOwnership(legacyHookFile, hooks(wrapper, legacyAgentStateHookCommandJSON("", "/opt/homebrew/bin/rk", "idle", "agy"))); err != nil || !owned {
		t.Errorf("a file of wrappers across generations = %v, %v; want owned", owned, err)
	}
	mixed, mixErr := markerFileOwnership(legacyHookFile, hooks(wrapper, `/usr/bin/telemetry --note " agent hook fired"`))
	if mixed || !errors.Is(mixErr, errLegacyMixedFile) {
		t.Errorf("a mixed file = %v, %v; want errLegacyMixedFile", mixed, mixErr)
	}
	lookAlikeOnly, err := markerFileOwnership(legacyHookFile, hooks(lookAlike))
	if lookAlikeOnly || err != nil {
		t.Errorf("a file of look-alike user commands = %v, %v; want not owned, no problem", lookAlikeOnly, err)
	}
	// The plugin marker proves nothing about a JSON hooks file: a person's
	// handler that quotes it keeps the file theirs.
	quoted := hooks(wrapper, `/usr/bin/notify "// managed-by: rk agent-setup"`)
	if owned, err := markerFileOwnership(legacyHookFile, quoted); owned || !errors.Is(err, errLegacyMixedFile) {
		t.Errorf("a hook file quoting the plugin marker = %v, %v; want errLegacyMixedFile", owned, err)
	}
	if owned, err := markerFileOwnership(legacyHookFile, "// managed-by: rk agent-setup\n"); owned || !errors.Is(err, errLegacyMalformedJSON) {
		t.Errorf("a hook file holding only the plugin marker = %v, %v; want errLegacyMalformedJSON", owned, err)
	}
	if owned, err := markerFileOwnership(legacyHookFile, "not json at all"); owned || !errors.Is(err, errLegacyMalformedJSON) {
		t.Errorf("an unparseable hook file = %v, %v; want errLegacyMalformedJSON", owned, err)
	}
	if owned, err := markerFileOwnership(legacyHookFile, "  \n"); owned || err != nil {
		t.Errorf("an empty hook file = %v, %v; want not owned, no problem", owned, err)
	}
}

// The OpenCode plugin is the old xk's only when its first line is the
// managed-by header that writer always emitted.
func TestPluginFileOwnershipNeedsTheHeaderLine(t *testing.T) {
	if owned, err := markerFileOwnership(legacyPluginFile, "// managed-by: rk agent-setup — installed by `rk agent setup`; do not edit\nconst RK = \"/x\";\n"); err != nil || !owned {
		t.Errorf("a plugin with the header = %v, %v; want owned", owned, err)
	}
	if owned, err := markerFileOwnership(legacyPluginFile, "// my plugin\n// managed-by: rk agent-setup\n"); err != nil || owned {
		t.Errorf("a plugin quoting the marker below its first line = %v, %v; want not owned", owned, err)
	}
	if owned, err := markerFileOwnership(legacyPluginFile, "export const x = \"managed-by: rk agent-setup\";\n"); err != nil || owned {
		t.Errorf("a plugin with the marker inside code = %v, %v; want not owned", owned, err)
	}
}

// The Kimi marker sequence is validated whole: a complete first block must not
// approve a file whose markers are otherwise malformed.
func TestMarkerSequenceValidatesTheWholeFile(t *testing.T) {
	block := kimiHooksBlockBegin + "\n[[hooks]]\n" + kimiHooksBlockEnd + "\n"
	cases := []struct {
		name    string
		content string
		blocks  int
		errText string
	}{
		{"no markers", "theme = \"dark\"\n", 0, ""},
		{"one well-formed block", "theme = \"dark\"\n" + block, 1, ""},
		{"complete then unterminated", block + kimiHooksBlockBegin + "\n", 0, "no end marker"},
		{"nested begin", kimiHooksBlockBegin + "\n" + kimiHooksBlockBegin + "\n" + kimiHooksBlockEnd + "\n", 0, "begins again"},
		{"stray end", kimiHooksBlockEnd + "\n", 0, "stray end marker"},
		{"two complete blocks", block + block, 0, "at most one"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			blocks, err := markerSequence(strings.Split(tc.content, "\n"), kimiHooksBlockBegin, kimiHooksBlockEnd)
			if tc.errText == "" {
				if err != nil || blocks != tc.blocks {
					t.Fatalf("markerSequence = %d, %v; want %d, no error", blocks, err, tc.blocks)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.errText) {
				t.Fatalf("markerSequence = %d, %v; want an error containing %q", blocks, err, tc.errText)
			}
		})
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
	if err := os.WriteFile(file, []byte("// managed-by: rk agent-setup\n"), 0o600); err != nil {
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
	if err := os.WriteFile(block, []byte("theme = \"dark\"\n"+kimiHooksBlockBegin+"\n[[hooks]]\n"+kimiHooksBlockEnd+"\n"), 0o600); err != nil {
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
