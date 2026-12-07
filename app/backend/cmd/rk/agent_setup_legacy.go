package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"rk/internal/tmux"
)

// agent_setup_legacy.go — the one-release hand-over of hook entries an older
// xk installed under the run-kit mark. gig shipped no --adopt flag (its
// Constitution IV keeps gig caller-neutral), so hexokit removes its own old
// entries before handing the CLIs to `gig events install` and after
// `gig events rm`. This file is deleted one release after 261207-nwno: when it
// goes, `xk agent setup` stops recognizing the run-kit generations, and
// `legacyFindings` disappears from doctor.

// What an older xk wrote: claude/codex/gemini nested JSON hooks, agy's named
// hook, copilot/opencode whole marker-owned files, and kimi's TOML block.
const (
	// rkHookMarker names the option the gen-1 inline hook wrote.
	rkHookMarker = tmux.LegacyAgentStateOption
	// rkHookMarkerAgentHook identifies the gen-2 `agent-hook` wrapper.
	rkHookMarkerAgentHook = " agent-hook "
	// rkHookMarkerAgentHookFamily identifies the gen-3 `agent hook` wrapper.
	rkHookMarkerAgentHookFamily = " agent hook "
	// rkNamedHookKey is the top-level key the old agy installer owned.
	rkNamedHookKey = "run-kit"
	// kimiHooksBlockBegin/End delimit the old kimi TOML block.
	kimiHooksBlockBegin = "# >>> rk agent hooks >>>"
	kimiHooksBlockEnd   = "# <<< rk agent hooks <<<"
	// skillManagedByMarker is the marker the old opencode plugin carried.
	skillManagedByMarker = "managed-by: rk agent-setup"
)

// legacyInstaller is how an older xk wrote a CLI's hooks.
type legacyInstaller int

const (
	legacyJSONHooks legacyInstaller = iota
	legacyNamedJSON
	legacyMarkerFile
	legacyMarkerBlock
)

// legacyTarget is one CLI the old installers wrote to.
type legacyTarget struct {
	provider     string
	kind         legacyInstaller
	settingsPath string
	filePath     string
	blockPath    string
}

// legacyTargets is the old install table's paths, unchanged.
func legacyTargets(home string) []legacyTarget {
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(home, ".codex")
	}
	copilotHome := os.Getenv("COPILOT_HOME")
	if copilotHome == "" {
		copilotHome = filepath.Join(home, ".copilot")
	}
	kimiHome := os.Getenv("KIMI_CODE_HOME")
	if kimiHome == "" {
		kimiHome = filepath.Join(home, ".kimi-code")
	}
	return []legacyTarget{
		{provider: "claude", kind: legacyJSONHooks, settingsPath: filepath.Join(home, claudeSettingsRelPath)},
		{provider: "codex", kind: legacyJSONHooks, settingsPath: filepath.Join(codexHome, "hooks.json")},
		{provider: "gemini", kind: legacyJSONHooks, settingsPath: filepath.Join(home, ".gemini", "settings.json")},
		{provider: "copilot", kind: legacyMarkerFile, filePath: filepath.Join(copilotHome, "hooks", "run-kit.json")},
		{provider: "kimi", kind: legacyMarkerBlock, blockPath: filepath.Join(kimiHome, "config.toml")},
		{provider: "opencode", kind: legacyMarkerFile, filePath: filepath.Join(home, ".config", "opencode", "plugins", "run-kit.js")},
		{provider: "agy", kind: legacyNamedJSON, settingsPath: filepath.Join(home, ".gemini", "config", "hooks.json")},
	}
}

// legacyRemoval is one target with entries to remove.
type legacyRemoval struct {
	target legacyTarget
	count  int
}

// planLegacyRemovals reports the legacy entries present on this machine, from
// file reads only. Read errors are skipped: an unreadable file cannot be
// proven ours.
func planLegacyRemovals(home string) []legacyRemoval {
	var out []legacyRemoval
	for _, t := range legacyTargets(home) {
		n, err := countLegacyEntries(t)
		if err != nil || n == 0 {
			continue
		}
		out = append(out, legacyRemoval{target: t, count: n})
	}
	return out
}

// legacyFinding is one file still carrying an older xk's entries, for doctor.
type legacyFinding struct {
	provider string
	path     string
	count    int
}

// legacyFindings is the doctor view of planLegacyRemovals.
func legacyFindings(home string) []legacyFinding {
	var out []legacyFinding
	for _, p := range planLegacyRemovals(home) {
		out = append(out, legacyFinding{provider: p.target.provider, path: p.target.path(), count: p.count})
	}
	return out
}

// removeLegacyPlan writes every planned removal, reporting each file changed.
func removeLegacyPlan(sink outputSink, plan []legacyRemoval) error {
	for _, p := range plan {
		changed, err := removeLegacyTarget(p.target)
		if err != nil {
			return fmt.Errorf("agent hooks: remove legacy entries from %s: %w", p.target.path(), err)
		}
		if changed {
			sink.Notef("%s: removed %d run-kit entries from %s.\n", p.target.provider, p.count, p.target.path())
		}
	}
	return nil
}

// path is the file a finding names.
func (t legacyTarget) path() string {
	switch t.kind {
	case legacyMarkerFile:
		return t.filePath
	case legacyMarkerBlock:
		return t.blockPath
	case legacyJSONHooks, legacyNamedJSON:
		return t.settingsPath
	}
	return ""
}

// countLegacyEntries counts the older xk's entries in one target.
func countLegacyEntries(t legacyTarget) (int, error) {
	//exhaustive:enforce
	switch t.kind {
	case legacyMarkerFile:
		content, exists, err := readFileIfExists(t.filePath)
		if err != nil || !exists {
			return 0, err
		}
		if markerFileOwned(content) {
			return 1, nil
		}
		return 0, nil
	case legacyMarkerBlock:
		content, err := readSkill(t.blockPath)
		if err != nil {
			return 0, err
		}
		if _, _, found, _ := markerBlockBounds(strings.Split(content, "\n"), kimiHooksBlockBegin, kimiHooksBlockEnd); found {
			return 1, nil
		}
		return 0, nil
	case legacyJSONHooks:
		settings, err := readSettings(t.settingsPath)
		if err != nil {
			return 0, err
		}
		return countLegacyRkEntries(settings), nil
	case legacyNamedJSON:
		settings, err := readSettings(t.settingsPath)
		if err != nil {
			return 0, err
		}
		if _, ok := settings[rkNamedHookKey]; ok {
			return 1, nil
		}
		return 0, nil
	}
	return 0, nil
}

// removeLegacyTarget removes the older xk's entries from one target and
// reports whether anything changed. Callers invoke it only after consent.
func removeLegacyTarget(t legacyTarget) (bool, error) {
	//exhaustive:enforce
	switch t.kind {
	case legacyMarkerFile:
		content, exists, err := readFileIfExists(t.filePath)
		if err != nil || !exists || !markerFileOwned(content) {
			return false, err
		}
		if err := os.Remove(t.filePath); err != nil {
			return false, err
		}
		_ = os.Remove(filepath.Dir(t.filePath))
		return true, nil
	case legacyMarkerBlock:
		current, err := readSkill(t.blockPath)
		if err != nil {
			return false, err
		}
		next, err := removeMarkerBlock(current, kimiHooksBlockBegin, kimiHooksBlockEnd)
		if err != nil || next == current {
			return false, err
		}
		mode := os.FileMode(0o600)
		if info, statErr := os.Stat(t.blockPath); statErr == nil {
			mode = info.Mode().Perm()
		}
		if err := os.MkdirAll(filepath.Dir(t.blockPath), 0o755); err != nil {
			return false, err
		}
		return true, os.WriteFile(t.blockPath, []byte(next), mode)
	case legacyJSONHooks:
		return removeLegacyJSON(t.settingsPath, unmergeHooks)
	case legacyNamedJSON:
		return removeLegacyJSON(t.settingsPath, unmergeNamedHook)
	}
	return false, nil
}

// removeLegacyJSON rewrites one JSON settings file after removing the owned
// entries. An unchanged document is not written.
func removeLegacyJSON(path string, unmerge func(map[string]any)) (bool, error) {
	current, err := readSettings(path)
	if err != nil {
		return false, err
	}
	next := cloneJSONMap(current)
	unmerge(next)
	if mustMarshalIndent(next) == mustMarshalIndent(current) {
		return false, nil
	}
	return true, writeSettings(path, next)
}

// --- ownership -----------------------------------------------------------------

// The generation of an installer wrapper. Zero means the command is not a
// wrapper.
const (
	hookGenInline    = 1 // writes the retired option itself
	hookGenAgentHook = 2 // delegates through the `agent-hook` root alias
	hookGenFamily    = 3 // delegates through `agent hook`
)

// The final inline installer walked up to the Claude process before stamping
// its pid.
const legacyPIDWalk = `p=$PPID; i=0; while [ $i -lt 3 ] && [ -n "$p" ] && [ "$(ps -o comm= -p "$p" 2>/dev/null)" != "claude" ]; do p=$(ps -o ppid= -p "$p" 2>/dev/null | tr -d " "); i=$((i+1)); done; [ "$(ps -o comm= -p "$p" 2>/dev/null)" = "claude" ] || p=""; `

func legacyOwnedHook(cmd string) bool {
	const guard = `sh -c '[ -n "$TMUX_PANE" ] || exit 0; `
	body, wrapped := strings.CutPrefix(cmd, guard)
	if !wrapped {
		return false
	}
	// Match each historical wrapper including its state payload and closing
	// quote. A command before or after the tmux write makes it user-authored.
	for _, state := range []string{agentStateActive, agentStateWaiting, agentStateIdle} {
		set := `tmux set-option -pt "$TMUX_PANE" ` + rkHookMarker + ` "` + state + `:$(date +%s)`
		end := `" 2>/dev/null || true'`
		switch body {
		case set + end, set + ":$PPID" + end, legacyPIDWalk + set + "${p:+:$p}" + end:
			return true
		}
	}
	return false
}

var hookInvocation = regexp.MustCompile(`"(/[^"]+)" (agent-hook|agent hook) --agent ([a-z][a-z0-9-]*) (active|idle|waiting|stamp) `)

// singlePathHookPath reports whether a release that wrote single-path wrappers
// would have embedded path.
func singlePathHookPath(path string) bool {
	return filepath.IsAbs(path) && !strings.ContainsAny(path, hookUnsafePathChars)
}

// delegatedHookGeneration regenerates the whole wrapper from the parameters it
// parses, so a prefix, suffix or extra shell operation belongs to the user.
func delegatedHookGeneration(cmd string) int {
	calls := hookInvocation.FindAllStringSubmatch(cmd, 3)
	if len(calls) < 1 || len(calls) > 2 {
		return 0
	}
	first := calls[0]
	stable := calls[len(calls)-1][1]
	if len(calls) == 2 {
		if validateHookPath(first[1]) != nil || validateHookPath(stable) != nil {
			return 0
		}
	} else if !singlePathHookPath(stable) {
		return 0
	}
	provider, state := first[3], first[4]
	if first[2] == "agent-hook" {
		body := fmt.Sprintf(`sh -c '[ -n "$TMUX_PANE" ] || exit 0; "%s" agent-hook --agent %s %s 2>/dev/null || true'`, stable, provider, state)
		if len(calls) == 1 && (cmd == body || cmd == "/bin/"+body) {
			return hookGenAgentHook
		}
		return 0
	}
	launcher := ""
	if len(calls) == 2 {
		launcher = first[1]
	}
	if cmd == legacyAgentStateHookCommand(launcher, stable, state, provider) ||
		cmd == legacyAgentStateHookCommandJSON(launcher, stable, state, provider) {
		return hookGenFamily
	}
	return 0
}

// rkHookGeneration reports which installer generation wrote cmd, or zero.
func rkHookGeneration(cmd string) int {
	if legacyOwnedHook(cmd) {
		return hookGenInline
	}
	return delegatedHookGeneration(cmd)
}

func rkHandlerCommand(value any) (string, bool) {
	handler := asMap(value)
	cmd, ok := handler["command"].(string)
	if !ok || (handler["type"] != nil && handler["type"] != "command") {
		return "", false
	}
	return cmd, rkHookGeneration(cmd) != 0
}

// legacyAgentStateHookCommand is the gen-3 wrapper format, kept only so the
// recognizer can regenerate it. The installers no longer write it.
func legacyAgentStateHookCommand(launcherPath, stablePath, state, provider string) string {
	if launcherPath == "" {
		return fmt.Sprintf(
			`/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "%s" agent hook --agent %s %s 2>/dev/null || true'`,
			stablePath, provider, state,
		)
	}
	return fmt.Sprintf(
		`/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "%s" agent hook --agent %s %s 2>/dev/null || "%s" agent hook --agent %s %s 2>/dev/null || true'`,
		launcherPath, provider, state, stablePath, provider, state,
	)
}

// legacyAgentStateHookCommandJSON is the gen-3 JSON-result variant, kept only
// for recognition (agy's old named hook).
func legacyAgentStateHookCommandJSON(launcherPath, stablePath, state, provider string) string {
	if launcherPath == "" {
		return fmt.Sprintf(
			`/bin/sh -c '[ -n "$TMUX_PANE" ] && "%s" agent hook --agent %s %s 2>/dev/null; echo "{}"'`,
			stablePath, provider, state,
		)
	}
	return fmt.Sprintf(
		`/bin/sh -c '[ -n "$TMUX_PANE" ] && { "%s" agent hook --agent %s %s 2>/dev/null || "%s" agent hook --agent %s %s 2>/dev/null; }; echo "{}"'`,
		launcherPath, provider, state, stablePath, provider, state,
	)
}

// --- removal -------------------------------------------------------------------

// unmergeHooks removes exactly the owned hook entries from every event array,
// leaving non-owned entries and all other config untouched.
func unmergeHooks(settings map[string]any) {
	hooksRoot := asMap(settings["hooks"])
	if hooksRoot == nil {
		return
	}
	for event, v := range hooksRoot {
		groups := asSlice(v)
		if len(groups) == 0 {
			continue
		}
		arr := removeRkEntries(groups)
		if len(arr) == 0 {
			delete(hooksRoot, event)
		} else {
			hooksRoot[event] = arr
		}
	}
	if len(hooksRoot) == 0 {
		delete(settings, "hooks")
	} else {
		settings["hooks"] = hooksRoot
	}
}

// removeRkEntries keeps a matcher group's other handlers in order; a group
// left with no handlers is dropped.
func removeRkEntries(arr []any) []any {
	var out []any
	for _, raw := range arr {
		entry := asMap(raw)
		handlers := asSlice(entry["hooks"])
		var user []any
		for _, h := range handlers {
			if _, owned := rkHandlerCommand(h); !owned {
				user = append(user, h)
			}
		}
		switch {
		case len(user) == len(handlers):
			out = append(out, raw)
		case len(user) > 0:
			entry["hooks"] = user
			out = append(out, entry)
		}
	}
	return out
}

// countLegacyRkEntries counts hook groups holding an owned handler.
func countLegacyRkEntries(settings map[string]any) int {
	n := 0
	for _, v := range asMap(settings["hooks"]) {
		for _, e := range asSlice(v) {
			for _, h := range asSlice(asMap(e)["hooks"]) {
				if _, owned := rkHandlerCommand(h); owned {
					n++
					break
				}
			}
		}
	}
	return n
}

// unmergeNamedHook removes exactly the old agy named entry.
func unmergeNamedHook(settings map[string]any) {
	delete(settings, rkNamedHookKey)
}

// markerFileOwned reports whether file content is wholly an older xk's: the
// managed-by marker, or a JSON hooks file whose every command carries an rk
// invocation marker.
func markerFileOwned(content string) bool {
	if strings.Contains(content, skillManagedByMarker) {
		return true
	}
	var doc map[string]any
	if json.Unmarshal([]byte(content), &doc) != nil {
		return false
	}
	hooks := asMap(doc["hooks"])
	if hooks == nil {
		return false
	}
	n := 0
	for _, ev := range hooks {
		for _, e := range asSlice(ev) {
			cmd, ok := asMap(e)["command"].(string)
			if !ok || (!strings.Contains(cmd, rkHookMarkerAgentHook) && !strings.Contains(cmd, rkHookMarkerAgentHookFamily)) {
				return false
			}
			n++
		}
	}
	return n > 0
}
