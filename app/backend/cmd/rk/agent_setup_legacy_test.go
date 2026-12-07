package main

import (
	"os"
	"strings"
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

func TestMarkerFileOwnedRequiresEveryCommandMarked(t *testing.T) {
	owned := `{"hooks":{"Stop":[{"type":"command","command":"/bin/sh -c '... agent hook ...'"}]}}`
	if !markerFileOwned(owned) {
		t.Error("a file whose every command carries the mark must be owned")
	}
	mixed := `{"hooks":{"Stop":[{"type":"command","command":"/bin/sh -c '... agent hook ...'"},{"type":"command","command":"/usr/bin/other"}]}}`
	if markerFileOwned(mixed) {
		t.Error("a mixed file must not be owned")
	}
	if markerFileOwned("// managed-by: rk agent-setup\n") != true {
		t.Error("a managed-by file must be owned")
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
	fileTarget := legacyTarget{provider: "opencode", kind: legacyMarkerFile, filePath: file}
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
